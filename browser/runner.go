package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// RunnerOptions configures a Runner.
type RunnerOptions struct {
	Manager  *Manager
	Registry *workflow.Registry
	Logger   *slog.Logger          // optional; nil discards logs
	Human    workflow.HumanHandler // optional default human handler
}

// Runner executes registered workflows.
//
// A Run validates input against the workflow's InputSchema and lazily starts a
// browser only if the workflow asks for browser capability. Persistent Profiles
// reuse one Worker and Context across Runs; ephemeral Profiles create and close
// a Context per Run. Pages are always closed at the end of a Run.
type Runner struct {
	manager  *Manager
	registry *workflow.Registry
	logger   *slog.Logger
	human    workflow.HumanHandler

	schemasMu sync.Mutex
	schemas   map[string]*jsonschema.Schema

	sessionMu sync.Mutex
	worker    *Worker
	contexts  map[string]*Context
	closed    bool
}

// RunOptions configures one Run.
type RunOptions struct {
	// Human overrides RunnerOptions.Human for this Run; nil uses the default.
	Human workflow.HumanHandler
	// Profile selects a persistent browser profile. Empty uses an ephemeral one.
	Profile string
}

// NewRunner validates required dependencies and creates a Runner.
func NewRunner(opts RunnerOptions) (*Runner, error) {
	if opts.Manager == nil {
		return nil, errors.New("browser: Manager is required")
	}
	if opts.Registry == nil {
		return nil, errors.New("browser: workflow Registry is required")
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Runner{
		manager:  opts.Manager,
		registry: opts.Registry,
		logger:   logger,
		human:    opts.Human,
		schemas:  make(map[string]*jsonschema.Schema),
		contexts: make(map[string]*Context),
	}, nil
}

// Close releases cached persistent contexts and the Runner's Worker. It is
// idempotent. Manager.Close also closes the Worker and its Contexts.
func (r *Runner) Close() error {
	r.sessionMu.Lock()
	if r.closed {
		r.sessionMu.Unlock()
		return nil
	}
	r.closed = true
	contexts := r.contexts
	r.contexts = nil
	worker := r.worker
	r.worker = nil
	r.sessionMu.Unlock()

	var errs []error
	for _, c := range contexts {
		if err := c.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if worker != nil {
		r.manager.Release(worker)
	}
	return errors.Join(errs...)
}

// Run executes the named workflow with input.
//
// Runner-level contract and infrastructure errors are returned as the second
// return value. A workflow's own error is recorded as StatusFailed in the
// result, and context cancellation always resolves to StatusCancelled.
func (r *Runner) Run(ctx context.Context, name string, input json.RawMessage, opts RunOptions) (workflow.Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return workflow.Result{Status: workflow.StatusCancelled}, nil
	}
	if opts.Profile != "" && !validProfileName(opts.Profile) {
		return workflow.Result{}, fmt.Errorf("%w: %q", ErrInvalidProfile, opts.Profile)
	}

	wf, ok := r.registry.Get(name)
	if !ok {
		return workflow.Result{}, fmt.Errorf("browser: workflow %q not found", name)
	}
	schema, err := r.schemaFor(wf)
	if err != nil {
		return workflow.Result{}, fmt.Errorf("browser: workflow %q input schema: %w", name, err)
	}
	if err := validateInput(schema, input); err != nil {
		return workflow.Result{}, fmt.Errorf("browser: workflow %q input: %w", name, err)
	}

	r.sessionMu.Lock()
	closed := r.closed
	r.sessionMu.Unlock()
	if closed {
		return workflow.Result{}, ErrClosed
	}

	state := &runState{runner: r, profile: opts.Profile, pages: make([]*Page, 0)}
	defer func() {
		if err := state.close(); err != nil {
			r.logger.Debug("browser: workflow browser cleanup failed", "workflow", name)
		}
	}()

	human := opts.Human
	if human == nil {
		human = r.human
	}
	if human == nil {
		human = unavailableHuman{}
	}
	runLogger := r.logger.With("workflow", name)
	env := &runEnvironment{
		logger: runLogger,
		human:  human,
		state:  state,
	}

	runLogger.Debug("browser: workflow run started")
	result, runErr := wf.Run(ctx, env, input)

	if ctx.Err() != nil {
		runLogger.Debug("browser: workflow run cancelled")
		return workflow.Result{Status: workflow.StatusCancelled}, nil
	}
	if runErr != nil {
		runLogger.Debug("browser: workflow run failed", "status", string(workflow.StatusFailed))
		return workflow.Result{Status: workflow.StatusFailed, Error: runErr.Error()}, nil
	}
	if err := validateWorkflowResult(result); err != nil {
		runLogger.Debug("browser: workflow result contract violation")
		return workflow.Result{}, err
	}
	runLogger.Debug("browser: workflow run finished", "status", string(result.Status))
	return result, nil
}

func (r *Runner) schemaFor(wf workflow.Workflow) (*jsonschema.Schema, error) {
	name := wf.Name()
	r.schemasMu.Lock()
	schema, ok := r.schemas[name]
	r.schemasMu.Unlock()
	if ok {
		return schema, nil
	}

	compiled, err := compileInputSchema(wf.InputSchema())
	if err != nil {
		return nil, err
	}
	r.schemasMu.Lock()
	if existing, ok := r.schemas[name]; ok {
		r.schemasMu.Unlock()
		return existing, nil
	}
	r.schemas[name] = compiled
	r.schemasMu.Unlock()
	return compiled, nil
}

func compileInputSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("empty schema")
	}
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	const resource = "workflow://input-schema"
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource(resource, document); err != nil {
		return nil, fmt.Errorf("add resource: %w", err)
	}
	compiled, err := compiler.Compile(resource)
	if err != nil {
		return nil, fmt.Errorf("compile: %w", err)
	}
	return compiled, nil
}

func validateInput(schema *jsonschema.Schema, input json.RawMessage) error {
	if len(bytes.TrimSpace(input)) == 0 {
		return errors.New("input is empty")
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(input))
	if err != nil {
		return fmt.Errorf("input is not valid JSON: %w", err)
	}
	if err := schema.Validate(instance); err != nil {
		return fmt.Errorf("does not match schema: %w", err)
	}
	return nil
}

func validateWorkflowResult(result workflow.Result) error {
	switch result.Status {
	case workflow.StatusSucceeded, workflow.StatusFailed, workflow.StatusRetryable,
		workflow.StatusNeedsHuman, workflow.StatusCancelled:
	default:
		return fmt.Errorf("browser: workflow returned invalid status %q", result.Status)
	}
	if len(result.Output) > 0 && !json.Valid(result.Output) {
		return errors.New("browser: workflow returned Output that is not valid JSON")
	}
	if result.Status == workflow.StatusFailed && strings.TrimSpace(result.Error) == "" {
		return errors.New("browser: workflow returned failed status without Result.Error")
	}
	if result.Status == workflow.StatusNeedsHuman && result.Human == nil {
		return errors.New("browser: workflow returned needs_human without Result.Human")
	}
	return nil
}

// acquireContext returns the Context for one Run. Persistent Profiles share a
// cached Context; ephemeral Profiles get a private Context that the Run closes.
func (r *Runner) acquireContext(ctx context.Context, profile string) (*Context, bool, error) {
	r.sessionMu.Lock()
	if r.closed {
		r.sessionMu.Unlock()
		return nil, false, ErrClosed
	}
	if profile != "" {
		if c := r.contexts[profile]; c != nil {
			if !c.isClosed() {
				r.sessionMu.Unlock()
				return c, false, nil
			}
			delete(r.contexts, profile)
		}
	}
	if r.worker == nil {
		worker, err := r.manager.Acquire(ctx)
		if err != nil {
			r.sessionMu.Unlock()
			return nil, false, err
		}
		r.worker = worker
	}
	worker := r.worker
	// Creating a persistent Context is serialized so concurrent Runs for the
	// same Profile cannot launch two browsers with the same user data dir.
	c, err := worker.NewContext(ctx, ContextOptions{Profile: profile})
	if err != nil {
		r.sessionMu.Unlock()
		return nil, false, err
	}
	if profile != "" {
		r.contexts[profile] = c
	}
	r.sessionMu.Unlock()
	return c, profile == "", nil
}

type runState struct {
	runner  *Runner
	profile string

	mu           sync.Mutex
	context      *Context
	localContext bool
	pages        []*Page
	closed       bool
}

func (s *runState) newPage(ctx context.Context) (workflow.Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrClosed
	}
	if s.context == nil {
		c, local, err := s.runner.acquireContext(ctx, s.profile)
		if err != nil {
			return nil, err
		}
		s.context = c
		s.localContext = local
	}
	page, err := s.context.NewPage(ctx)
	if err != nil {
		return nil, err
	}
	s.pages = append(s.pages, page)
	return page, nil
}

func (s *runState) close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	pages := s.pages
	s.pages = nil
	c := s.context
	s.context = nil
	local := s.localContext
	s.localContext = false
	s.mu.Unlock()

	var errs []error
	for _, page := range pages {
		if err := page.Close(); err != nil && !errors.Is(err, ErrClosed) {
			errs = append(errs, err)
		}
	}
	if local && c != nil {
		if err := c.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type runEnvironment struct {
	logger *slog.Logger
	human  workflow.HumanHandler
	state  *runState
}

func (e *runEnvironment) Logger() *slog.Logger         { return e.logger }
func (e *runEnvironment) Human() workflow.HumanHandler { return e.human }
func (e *runEnvironment) Browser() workflow.Browser {
	return &runBrowser{state: e.state}
}

type runBrowser struct {
	state *runState
}

func (b *runBrowser) NewPage(ctx context.Context) (workflow.Page, error) {
	return b.state.newPage(ctx)
}

type unavailableHuman struct{}

func (unavailableHuman) Request(context.Context, workflow.HumanRequest) (workflow.HumanResponse, error) {
	return workflow.HumanResponse{}, workflow.ErrHumanUnavailable
}
