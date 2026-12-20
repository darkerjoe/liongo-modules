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
// A Run acquires one Worker from the Manager, validates input against the
// workflow's InputSchema, and lazily starts a browser Context only if the
// workflow asks for browser capability. The Worker and Context are closed when
// the Run returns.
type Runner struct {
	manager  *Manager
	registry *workflow.Registry
	logger   *slog.Logger
	human    workflow.HumanHandler

	schemasMu sync.Mutex
	schemas   map[string]*jsonschema.Schema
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
	}, nil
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

	worker, err := r.manager.Acquire(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return workflow.Result{Status: workflow.StatusCancelled}, nil
		}
		return workflow.Result{}, fmt.Errorf("browser: acquire worker for workflow %q: %w", name, err)
	}
	defer r.manager.Release(worker)

	state := &runState{worker: worker, profile: opts.Profile}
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

type runState struct {
	worker  *Worker
	profile string

	mu      sync.Mutex
	context *Context
	closed  bool
}

func (s *runState) newPage(ctx context.Context) (workflow.Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrClosed
	}
	if s.context == nil {
		c, err := s.worker.NewContext(ctx, ContextOptions{Profile: s.profile})
		if err != nil {
			return nil, err
		}
		s.context = c
	}
	page, err := s.context.NewPage(ctx)
	if err != nil {
		return nil, err
	}
	return page, nil
}

func (s *runState) close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	c := s.context
	s.context = nil
	s.mu.Unlock()
	if c != nil {
		return c.Close()
	}
	return nil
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
