// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/workflow/workflow
// +----------------------------------------------------------------------
// Package workflow defines the Liongo browser Workflow SPI.
//
// Platform workflows are trusted Go code maintained as independent Go modules.
// They import this package, implement Workflow, and are registered explicitly
// by the application. The package depends only on the standard library.
package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Status is the terminal status of one Run.
type Status string

const (
	StatusSucceeded  Status = "succeeded"
	StatusFailed     Status = "failed"
	StatusRetryable  Status = "retryable"
	StatusNeedsHuman Status = "needs_human"
	StatusCancelled  Status = "cancelled"
)

// RiskLevel is the declared risk level of a workflow.
type RiskLevel string

const (
	RiskLow    RiskLevel = "low"
	RiskMedium RiskLevel = "medium"
	RiskHigh   RiskLevel = "high"
)

// Risk is the risk declaration every workflow must provide. It is a
// declaration, not a sandbox or an approval mechanism.
type Risk struct {
	Level        RiskLevel
	Capabilities []string // e.g. browser, network, publish, upload, credentials, human
	Description  string
}

// Maturity is the declared quality/maturity grade of a platform workflow.
type Maturity string

const (
	MaturityExperimental Maturity = "experimental"
	MaturityStable       Maturity = "stable"
	MaturityDeprecated   Maturity = "deprecated"
)

// Workflow is the contract implemented by a platform workflow.
type Workflow interface {
	// Name is a stable identifier across versions, conventionally
	// "<platform>.<action>", for example "douyin.publish".
	Name() string
	// Version is the workflow's own SemVer, not the framework version.
	Version() string
	Description() string
	Maturity() Maturity
	Risk() Risk
	// InputSchema must be a valid JSON Schema.
	InputSchema() json.RawMessage

	Run(ctx context.Context, env Environment, input json.RawMessage) (Result, error)
}

// Result is the outcome of one Run. The handling of a non-nil error returned
// by Run is described in the browser project Workflow SPI documentation
// (api/workflow-spi.md).
type Result struct {
	Status     Status
	Output     json.RawMessage // optional; must be valid JSON when non-empty
	Error      string          // readable reason for failed/retryable; no secrets
	RetryAfter time.Duration   // advisory hint for retryable; zero means no hint
	Human      *HumanRequest   // required when Status is StatusNeedsHuman
}

// Environment is provided by a runner for one workflow execution.
type Environment interface {
	// Logger never returns nil.
	Logger() *slog.Logger
	// Human never returns nil; Request returns ErrHumanUnavailable when human
	// interaction is not configured.
	Human() HumanHandler
	// Browser returns nil when browser capability is not available.
	Browser() Browser
}

// Browser is the browser capability port implemented by the browser runtime.
type Browser interface {
	NewPage(ctx context.Context) (Page, error)
}

// Regional operations supported by a Page, frame, or shadow root.
type Region interface {
	Eval(ctx context.Context, expression string, args ...any) (any, error)
	WaitVisible(ctx context.Context, selector string, timeout time.Duration) error
	Click(ctx context.Context, selector string) error
	Fill(ctx context.Context, selector, value string) error
	Type(ctx context.Context, selector, text string) error
	Press(ctx context.Context, selector, key string) error
	Upload(ctx context.Context, selector string, files []string) error
	DropFiles(ctx context.Context, selector string, files []string) error
	HTML(ctx context.Context) (string, error)
	Screenshot(ctx context.Context) ([]byte, error)
}

// Cookie is a browser cookie exposed to Workflows. Cookie values are sensitive
// secrets and must never be logged or returned through public workflow output.
type Cookie struct {
	Name     string
	Value    string
	Domain   string
	Path     string
	URL      string
	Expires  time.Time
	HTTPOnly bool
	Secure   bool
	SameSite string
}

// Download describes one completed browser download.
type Download struct {
	Path              string
	SuggestedFilename string
	GUID              string
}

// NetworkEventType identifies a network observation event.
type NetworkEventType string

const (
	NetworkEventRequest  NetworkEventType = "request"
	NetworkEventResponse NetworkEventType = "response"
	NetworkEventFinished NetworkEventType = "finished"
)

// NetworkRequest is a browser network request observed by a Workflow.
type NetworkRequest struct {
	ID           string
	URL          string
	Method       string
	ResourceType string
	Headers      map[string]string
	Body         []byte
}

// NetworkResponse is a browser network response observed by a Workflow.
type NetworkResponse struct {
	ID         string
	URL        string
	Status     int
	StatusText string
	Headers    map[string]string
	MIMEType   string
	Body       []byte
	BodyError  string
}

// NetworkEvent is delivered to an ObserveNetwork handler.
type NetworkEvent struct {
	Type     NetworkEventType
	Request  *NetworkRequest
	Response *NetworkResponse
}

// NetworkHandler receives read-only network observations.
type NetworkHandler func(event NetworkEvent)

// NetworkAction is the decision returned by an InterceptRequests handler.
type NetworkAction int

const (
	NetworkContinue NetworkAction = iota
	NetworkAbort
	NetworkFulfill
)

// NetworkDecision controls one intercepted request.
type NetworkDecision struct {
	Action NetworkAction
	// Request may modify URL, Method, Headers, or Body when Action is
	// NetworkContinue.
	Request *NetworkRequest
	// Response is used when Action is NetworkFulfill.
	Response *NetworkResponse
	// FailReason is an optional CDP Network.ErrorReason when Action is
	// NetworkAbort; empty uses "Aborted".
	FailReason string
}

// NetworkInterceptor handles one matched request. It must be safe for
// concurrent calls.
type NetworkInterceptor func(ctx context.Context, req NetworkRequest) (NetworkDecision, error)

// ErrCheckpointUnavailable is returned when a workflow uses checkpoint APIs
// without a configured checkpoint store/key.
var ErrCheckpointUnavailable = errors.New("workflow: checkpoint unavailable")

// CheckpointStore persists workflow-specific JSON checkpoints. Implementations
// are responsible for durable storage, isolation, encryption, and expiry.
type CheckpointStore interface {
	Load(ctx context.Context, key string) (state json.RawMessage, ok bool, err error)
	Save(ctx context.Context, key string, state json.RawMessage) error
	Delete(ctx context.Context, key string) error
}

// CheckpointEnvironment is the optional Environment extension that exposes a
// per-Run checkpoint to a Workflow.
type CheckpointEnvironment interface {
	CheckpointKey() string
	Checkpoint() json.RawMessage
	SaveCheckpoint(ctx context.Context, state json.RawMessage) error
	DeleteCheckpoint(ctx context.Context) error
}

// Page is the page capability port implemented by the browser runtime.
type Page interface {
	Region
	Navigate(ctx context.Context, url string) error
	URL() string
	Frame(ctx context.Context, selector string) (Region, error)
	Shadow(ctx context.Context, selector string) (Region, error)
	Cookies(ctx context.Context, urls []string) ([]Cookie, error)
	SetCookies(ctx context.Context, cookies []Cookie) error
	ClearCookies(ctx context.Context) error
	LocalStorage(ctx context.Context) (map[string]string, error)
	SetLocalStorage(ctx context.Context, values map[string]string) error
	ClearLocalStorage(ctx context.Context) error
	SessionStorage(ctx context.Context) (map[string]string, error)
	SetSessionStorage(ctx context.Context, values map[string]string) error
	ClearSessionStorage(ctx context.Context) error
	Download(ctx context.Context, selector, dir string) (Download, error)
	BlockURLs(ctx context.Context, patterns []string) error
	ObserveNetwork(ctx context.Context, handler NetworkHandler) (stop func(), err error)
	InterceptRequests(ctx context.Context, pattern string, interceptor NetworkInterceptor) (stop func(), err error)
	Close() error
}

// HumanKind identifies the kind of human interaction requested.
type HumanKind string

const (
	HumanQRCode       HumanKind = "qrcode"
	HumanCaptcha      HumanKind = "captcha"
	HumanConfirmation HumanKind = "confirmation"
	HumanInput        HumanKind = "input"
)

// HumanRequest describes one human interaction request.
type HumanRequest struct {
	Kind   HumanKind
	Prompt string
	URL    string
	Image  []byte   // e.g. QR code or CAPTCHA PNG; sensitive data
	Fields []string // field names expected for HumanInput
}

// HumanResponse is the result of one human interaction.
type HumanResponse struct {
	Confirmed bool
	Fields    map[string]string
}

// ErrHumanUnavailable is returned when no human handler is configured.
var ErrHumanUnavailable = errors.New("workflow: human handler unavailable")

// HumanHandler asks a human to complete a step and returns the response.
type HumanHandler interface {
	Request(ctx context.Context, req HumanRequest) (HumanResponse, error)
}

// Registry is an explicit, concurrency-safe workflow registry.
//
// A Registry never registers workflows through init and never exposes them to
// MCP by itself. The zero value is ready for use.
type Registry struct {
	mu        sync.RWMutex
	workflows map[string]Workflow
}

// NewRegistry creates an empty Registry.
func NewRegistry() *Registry {
	return &Registry{workflows: make(map[string]Workflow)}
}

// Register validates and adds w. Duplicate names are rejected.
func (r *Registry) Register(w Workflow) error {
	if isNilWorkflow(w) {
		return errors.New("workflow: workflow is nil")
	}
	if err := validateWorkflow(w); err != nil {
		return err
	}
	name := w.Name()

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.workflows == nil {
		r.workflows = make(map[string]Workflow)
	}
	if _, exists := r.workflows[name]; exists {
		return fmt.Errorf("workflow: %q already registered", name)
	}
	r.workflows[name] = w
	return nil
}

// Get returns the workflow registered under name.
func (r *Registry) Get(name string) (Workflow, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	w, ok := r.workflows[name]
	return w, ok
}

// List returns registered workflows sorted by name.
func (r *Registry) List() []Workflow {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.workflows))
	for name := range r.workflows {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Workflow, 0, len(names))
	for _, name := range names {
		out = append(out, r.workflows[name])
	}
	return out
}

func isNilWorkflow(w Workflow) bool {
	if w == nil {
		return true
	}
	v := reflect.ValueOf(w)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

func validateWorkflow(w Workflow) error {
	name := w.Name()
	if name == "" {
		return errors.New("workflow: Name is required")
	}
	if strings.IndexFunc(name, unicode.IsSpace) >= 0 {
		return fmt.Errorf("workflow: Name %q must not contain whitespace", name)
	}
	if !validSemver(w.Version()) {
		return fmt.Errorf("workflow: Version %q must be SemVer", w.Version())
	}
	if strings.TrimSpace(w.Description()) == "" {
		return errors.New("workflow: Description is required")
	}
	if !validMaturity(w.Maturity()) {
		return fmt.Errorf("workflow: invalid Maturity %q", w.Maturity())
	}

	risk := w.Risk()
	if !validRiskLevel(risk.Level) {
		return fmt.Errorf("workflow: invalid Risk.Level %q", risk.Level)
	}
	if strings.TrimSpace(risk.Description) == "" {
		return errors.New("workflow: Risk.Description is required")
	}
	if len(risk.Capabilities) == 0 {
		return errors.New("workflow: Risk.Capabilities is required")
	}
	for _, capability := range risk.Capabilities {
		if strings.TrimSpace(capability) == "" {
			return errors.New("workflow: Risk.Capabilities must not contain empty entries")
		}
	}

	schema := w.InputSchema()
	if len(schema) == 0 || !json.Valid(schema) {
		return errors.New("workflow: InputSchema must be valid JSON")
	}
	return nil
}

func validMaturity(m Maturity) bool {
	switch m {
	case MaturityExperimental, MaturityStable, MaturityDeprecated:
		return true
	default:
		return false
	}
}

func validRiskLevel(level RiskLevel) bool {
	switch level {
	case RiskLow, RiskMedium, RiskHigh:
		return true
	default:
		return false
	}
}

func validSemver(v string) bool {
	if v == "" {
		return false
	}
	if i := strings.IndexByte(v, '+'); i >= 0 {
		if !validBuildMetadata(v[i+1:]) {
			return false
		}
		v = v[:i]
	}
	if i := strings.IndexByte(v, '-'); i >= 0 {
		if !validPrerelease(v[i+1:]) {
			return false
		}
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if !isAllDigits(part) {
			return false
		}
		if len(part) > 1 && part[0] == '0' {
			return false
		}
	}
	return true
}

func validPrerelease(s string) bool {
	if s == "" {
		return false
	}
	for _, identifier := range strings.Split(s, ".") {
		if identifier == "" {
			return false
		}
		if isAllDigits(identifier) && len(identifier) > 1 && identifier[0] == '0' {
			return false
		}
		for _, r := range identifier {
			if !isIdentifierChar(r) {
				return false
			}
		}
	}
	return true
}

func validBuildMetadata(s string) bool {
	if s == "" {
		return false
	}
	for _, identifier := range strings.Split(s, ".") {
		if identifier == "" {
			return false
		}
		for _, r := range identifier {
			if !isIdentifierChar(r) {
				return false
			}
		}
	}
	return true
}

func isIdentifierChar(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-'
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
