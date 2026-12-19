// Package browser provides the generic Liongo browser runtime and Workflow SPI.
//
// It intentionally contains no platform publishing workflows. Runtime behavior
// (manager, worker, context, page) belongs to T-004; the public signatures in
// this package are frozen by ADR-0006 and design/browser-api.md.
package browser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
)

var errNotImplemented = errors.New("browser: not implemented")

// ManagerOptions configures a Manager.
type ManagerOptions struct {
	ExecutablePath string       // empty: locate Chrome/Chromium automatically
	UserDataRoot   string       // browser data root; must not point into a repository
	Headless       bool         // final default is determined by T-004 smoke tests
	NoSandbox      bool         // default false; no-sandbox must be enabled explicitly
	MaxWorkers     int          // <= 0: implementation default
	Logger         *slog.Logger // optional; nil discards logs
}

// Manager owns a pool of browser workers and their lifecycle.
type Manager struct {
	opts ManagerOptions
}

// NewManager validates options and creates a Manager.
//
// TODO(T-004): validate options and implement worker lifecycle.
func NewManager(opts ManagerOptions) (*Manager, error) {
	return &Manager{opts: opts}, nil
}

// Acquire obtains a Worker, blocking until one is available, ctx is cancelled,
// or the Manager is closed.
func (m *Manager) Acquire(ctx context.Context) (*Worker, error) {
	return nil, fmt.Errorf("%w: Acquire (T-004)", errNotImplemented)
}

// Release returns a Worker to the pool.
func (m *Manager) Release(w *Worker) {}

// Close shuts down all Workers. It is idempotent.
func (m *Manager) Close() error { return nil }

// Worker is one browser process/configuration unit that hosts Contexts.
type Worker struct{}

// NewContext creates an isolated browsing context.
func (w *Worker) NewContext(ctx context.Context, opts ContextOptions) (*Context, error) {
	return nil, fmt.Errorf("%w: NewContext (T-004)", errNotImplemented)
}

// Close shuts down the Worker. It is idempotent.
func (w *Worker) Close() error { return nil }

// ContextOptions configures a browsing context.
type ContextOptions struct {
	// Profile empty: ephemeral context. Non-empty: use the named persistent
	// profile under the Manager's UserDataRoot.
	Profile string
}

// Context is an isolated browsing context that hosts pages.
type Context struct{}

// NewPage opens a page in this context.
func (c *Context) NewPage(ctx context.Context) (*Page, error) {
	return nil, fmt.Errorf("%w: NewPage (T-004)", errNotImplemented)
}

// Close disposes the Context. It is idempotent.
func (c *Context) Close() error { return nil }

// Page is a browser page/tab. It implements the Workflow SPI page port.
type Page struct{}

// Navigate navigates to url and waits for completion.
func (p *Page) Navigate(ctx context.Context, url string) error {
	return fmt.Errorf("%w: Navigate (T-004)", errNotImplemented)
}

// URL returns the current page URL.
func (p *Page) URL() string { return "" }

// Eval evaluates expression and returns a JSON-serializable result.
func (p *Page) Eval(ctx context.Context, expression string, args ...any) (any, error) {
	return nil, fmt.Errorf("%w: Eval (T-004)", errNotImplemented)
}

// WaitVisible waits until selector matches a visible element.
func (p *Page) WaitVisible(ctx context.Context, selector string, timeout time.Duration) error {
	return fmt.Errorf("%w: WaitVisible (T-004)", errNotImplemented)
}

// Click clicks the element matched by selector.
func (p *Page) Click(ctx context.Context, selector string) error {
	return fmt.Errorf("%w: Click (T-004)", errNotImplemented)
}

// Fill fills the element matched by selector with value.
func (p *Page) Fill(ctx context.Context, selector, value string) error {
	return fmt.Errorf("%w: Fill (T-004)", errNotImplemented)
}

// Upload uploads files through the file input matched by selector.
func (p *Page) Upload(ctx context.Context, selector string, files []string) error {
	return fmt.Errorf("%w: Upload (T-004)", errNotImplemented)
}

// Screenshot captures the page as PNG bytes.
func (p *Page) Screenshot(ctx context.Context) ([]byte, error) {
	return nil, fmt.Errorf("%w: Screenshot (T-004)", errNotImplemented)
}

// HTML returns the current page HTML.
func (p *Page) HTML(ctx context.Context) (string, error) {
	return "", fmt.Errorf("%w: HTML (T-004)", errNotImplemented)
}

// Close closes the page. It is idempotent.
func (p *Page) Close() error { return nil }

// Compile-time assertion: the runtime Page implements the Workflow SPI port.
var _ workflow.Page = (*Page)(nil)
