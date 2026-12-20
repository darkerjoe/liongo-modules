package browser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/chromedp/chromedp"
)

// ManagerOptions configures a Manager.
type ManagerOptions struct {
	ExecutablePath string       // empty: locate Chrome/Chromium automatically
	UserDataRoot   string       // empty: Manager creates a temporary root and removes it on Close
	Headless       bool         // true: headless browser; false: visible window
	NoSandbox      bool         // default false; no-sandbox must be enabled explicitly
	MaxWorkers     int          // <= 0: implementation default (1)
	Logger         *slog.Logger // optional; nil discards logs
}

// Manager limits concurrent browser workers and owns their lifecycle.
//
// Workers are not pooled browser processes: Acquire returns a fresh Worker,
// and Release closes that Worker and all of its Contexts before freeing the
// concurrency slot.
type Manager struct {
	opts       ManagerOptions
	logger     *slog.Logger
	maxWorkers int
	rootDir    string
	ownsRoot   bool
	allocOpts  []chromedp.ExecAllocatorOption

	sem       chan struct{}
	closeCh   chan struct{}
	closeOnce sync.Once
	closeErr  error
	closed    atomic.Bool

	workersMu sync.Mutex
	workers   map[*Worker]struct{}

	profilesMu sync.Mutex
	profiles   map[string]struct{}
}

// NewManager validates options and creates a Manager. It does not start a
// browser process; browsers are started by Context creation.
func NewManager(opts ManagerOptions) (*Manager, error) {
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	maxWorkers := opts.MaxWorkers
	if maxWorkers <= 0 {
		maxWorkers = 1
	}

	rootDir := opts.UserDataRoot
	ownsRoot := false
	if rootDir == "" {
		dir, err := os.MkdirTemp("", "liongo-browser-")
		if err != nil {
			return nil, fmt.Errorf("browser: create temporary user data root: %w", err)
		}
		rootDir = dir
		ownsRoot = true
	} else {
		abs, err := filepath.Abs(rootDir)
		if err != nil {
			return nil, fmt.Errorf("browser: resolve user data root: %w", err)
		}
		if err := os.MkdirAll(abs, 0o700); err != nil {
			return nil, fmt.Errorf("browser: create user data root: %w", err)
		}
		rootDir = abs
	}
	cleanup := func() {
		if ownsRoot {
			_ = os.RemoveAll(rootDir)
		}
	}

	if opts.ExecutablePath != "" {
		info, err := os.Stat(opts.ExecutablePath)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("browser: executable path: %w", err)
		}
		if info.IsDir() {
			cleanup()
			return nil, fmt.Errorf("browser: executable path %q is a directory", opts.ExecutablePath)
		}
	}

	allocOpts := make([]chromedp.ExecAllocatorOption, 0, len(chromedp.DefaultExecAllocatorOptions)+4)
	allocOpts = append(allocOpts, chromedp.DefaultExecAllocatorOptions[:]...)
	if !opts.Headless {
		allocOpts = append(allocOpts, chromedp.VisibleWindow)
	}
	if opts.ExecutablePath != "" {
		allocOpts = append(allocOpts, chromedp.ExecPath(opts.ExecutablePath))
	}
	if opts.NoSandbox {
		allocOpts = append(allocOpts, chromedp.NoSandbox)
	}

	return &Manager{
		opts:       opts,
		logger:     logger,
		maxWorkers: maxWorkers,
		rootDir:    rootDir,
		ownsRoot:   ownsRoot,
		allocOpts:  allocOpts,
		sem:        make(chan struct{}, maxWorkers),
		closeCh:    make(chan struct{}),
		workers:    make(map[*Worker]struct{}),
		profiles:   make(map[string]struct{}),
	}, nil
}

// Acquire reserves a worker slot and returns a fresh Worker. It blocks until a
// slot is available, ctx is cancelled, or the Manager is closed.
func (m *Manager) Acquire(ctx context.Context) (*Worker, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m.closed.Load() {
		return nil, ErrClosed
	}

	select {
	case m.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-m.closeCh:
		return nil, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		<-m.sem
		return nil, err
	}

	w := newWorker(m)
	m.workersMu.Lock()
	if m.closed.Load() {
		m.workersMu.Unlock()
		<-m.sem
		return nil, ErrClosed
	}
	m.workers[w] = struct{}{}
	m.workersMu.Unlock()
	m.logger.Debug("browser: worker acquired")
	return w, nil
}

// Release closes the Worker (and all of its Contexts) and frees its slot.
// Calling Release more than once, or with a Worker from another Manager, is a
// no-op.
func (m *Manager) Release(w *Worker) {
	if w == nil || w.manager != m {
		return
	}
	if !w.markReleased() {
		return
	}
	if err := w.Close(); err != nil {
		m.logger.Debug("browser: close worker during release failed")
	}
	m.workersMu.Lock()
	delete(m.workers, w)
	m.workersMu.Unlock()
	<-m.sem
	m.logger.Debug("browser: worker released")
}

// Close closes all active Workers and removes the temporary user data root if
// the Manager created one. It is idempotent.
func (m *Manager) Close() error {
	m.closeOnce.Do(func() {
		m.closed.Store(true)
		close(m.closeCh)

		m.workersMu.Lock()
		workers := make([]*Worker, 0, len(m.workers))
		for w := range m.workers {
			workers = append(workers, w)
		}
		m.workers = nil
		m.workersMu.Unlock()

		var errs []error
		for _, w := range workers {
			if err := w.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		if m.ownsRoot {
			if err := os.RemoveAll(m.rootDir); err != nil {
				errs = append(errs, fmt.Errorf("browser: remove user data root: %w", err))
			}
		}
		m.closeErr = errors.Join(errs...)
	})
	return m.closeErr
}

func (m *Manager) claimProfile(name string) error {
	m.profilesMu.Lock()
	defer m.profilesMu.Unlock()
	if m.closed.Load() {
		return ErrClosed
	}
	if _, ok := m.profiles[name]; ok {
		return fmt.Errorf("%w: %q", ErrProfileInUse, name)
	}
	m.profiles[name] = struct{}{}
	return nil
}

func (m *Manager) releaseProfile(name string) {
	m.profilesMu.Lock()
	defer m.profilesMu.Unlock()
	delete(m.profiles, name)
}
