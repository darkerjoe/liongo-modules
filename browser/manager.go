// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/manager
// +----------------------------------------------------------------------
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
	"time"
)

const (
	defaultIdleTimeout         = 5 * time.Minute
	defaultHealthCheckInterval = 30 * time.Second
	defaultPagePoolSize        = 4
)

// ManagerOptions configures a Manager.
type ManagerOptions struct {
	ExecutablePath      string        // empty: check LIONGO_BROWSER_PATH, then locate a system browser
	AutoDownloadBrowser bool          // true: allow Rod to download a pinned Chromium when no executable is found
	UserDataRoot        string        // empty: Manager creates a temporary root and removes it on Close
	Headless            bool          // true: headless browser; false: visible window
	NoSandbox           bool          // default false; no-sandbox must be enabled explicitly
	MaxWorkers          int           // <= 0: implementation default (1)
	IdleTimeout         time.Duration // <= 0: implementation default (5m)
	HealthCheckInterval time.Duration // <= 0: implementation default (30s)
	PagePoolSize        int           // <= 0: implementation default (4)
	Logger              *slog.Logger  // optional; nil discards logs
}

// Manager limits concurrent browser workers, owns the persistent browser pool,
// and manages idle/browser health.
//
// Workers are execution leases: Acquire returns a fresh Worker and Release
// closes that Worker and all of its Context leases. Persistent browser
// sessions are owned by the Manager and reused across Context leases until
// their idle timeout or Manager.Close.
type Manager struct {
	opts           ManagerOptions
	logger         *slog.Logger
	maxWorkers     int
	rootDir        string
	ownsRoot       bool
	executablePath string

	idleTimeout         time.Duration
	healthCheckInterval time.Duration
	pagePoolSize        int

	sem       chan struct{}
	closeCh   chan struct{}
	closeOnce sync.Once
	closeErr  error
	closed    atomic.Bool

	workersMu sync.Mutex
	workers   map[*Worker]struct{}

	sessionsMu  sync.Mutex
	sessions    map[string]*browserSession
	allSessions map[*browserSession]struct{}
	janitorWG   sync.WaitGroup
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
	idleTimeout := opts.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = defaultIdleTimeout
	}
	healthCheckInterval := opts.HealthCheckInterval
	if healthCheckInterval <= 0 {
		healthCheckInterval = defaultHealthCheckInterval
	}
	pagePoolSize := opts.PagePoolSize
	if pagePoolSize <= 0 {
		pagePoolSize = defaultPagePoolSize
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

	executablePath := opts.ExecutablePath
	if executablePath == "" {
		executablePath = os.Getenv("LIONGO_BROWSER_PATH")
	}
	if executablePath != "" {
		info, err := os.Stat(executablePath) // #nosec G703 -- operator-supplied browser executable path
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("browser: executable path: %w", err)
		}
		if info.IsDir() {
			cleanup()
			return nil, fmt.Errorf("browser: executable path %q is a directory", executablePath)
		}
	}
	opts.ExecutablePath = executablePath

	m := &Manager{
		opts:                opts,
		logger:              logger,
		maxWorkers:          maxWorkers,
		rootDir:             rootDir,
		ownsRoot:            ownsRoot,
		executablePath:      executablePath,
		idleTimeout:         idleTimeout,
		healthCheckInterval: healthCheckInterval,
		pagePoolSize:        pagePoolSize,
		sem:                 make(chan struct{}, maxWorkers),
		closeCh:             make(chan struct{}),
		workers:             make(map[*Worker]struct{}),
		sessions:            make(map[string]*browserSession),
		allSessions:         make(map[*browserSession]struct{}),
	}
	m.janitorWG.Add(1)
	go func() {
		defer m.janitorWG.Done()
		m.janitor()
	}()
	return m, nil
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

// Release closes the Worker (and releases all of its Context leases) and frees
// its slot. Persistent browser sessions remain in the Manager pool until their
// idle timeout or Manager.Close. Calling Release more than once, or with a
// Worker from another Manager, is a no-op.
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

// Close closes all active Workers, all pooled browser sessions, and removes
// the temporary user data root if the Manager created one. It is idempotent.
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

		m.sessionsMu.Lock()
		sessions := make([]*browserSession, 0, len(m.allSessions))
		for s := range m.allSessions {
			sessions = append(sessions, s)
		}
		m.sessions = nil
		m.allSessions = nil
		m.sessionsMu.Unlock()
		for _, s := range sessions {
			if err := s.close(); err != nil {
				errs = append(errs, err)
			}
		}
		m.janitorWG.Wait()
		if m.ownsRoot {
			if err := os.RemoveAll(m.rootDir); err != nil {
				errs = append(errs, fmt.Errorf("browser: remove user data root: %w", err))
			}
		}
		m.closeErr = errors.Join(errs...)
	})
	return m.closeErr
}

func (m *Manager) janitor() {
	ticker := time.NewTicker(m.healthCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-m.closeCh:
			return
		case <-ticker.C:
			m.checkSessions()
		}
	}
}

func (m *Manager) checkSessions() {
	m.sessionsMu.Lock()
	sessions := make([]*browserSession, 0, len(m.allSessions))
	for s := range m.allSessions {
		sessions = append(sessions, s)
	}
	m.sessionsMu.Unlock()
	for _, s := range sessions {
		if s.isClosed() || !s.healthy() {
			m.removeSession(s)
		}
	}
}

func (m *Manager) removeSession(s *browserSession) {
	m.sessionsMu.Lock()
	if s.profileName != "" && m.sessions[s.profileName] == s {
		delete(m.sessions, s.profileName)
	}
	delete(m.allSessions, s)
	m.sessionsMu.Unlock()
	_ = s.closeForced()
}

func (m *Manager) acquireSession(ctx context.Context, profile string) (*browserSession, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if profile != "" {
		for {
			m.sessionsMu.Lock()
			if m.closed.Load() {
				m.sessionsMu.Unlock()
				return nil, ErrClosed
			}
			if s := m.sessions[profile]; s != nil {
				if !s.isClosed() && s.healthy() {
					s.mu.Lock()
					s.refs++
					if s.idleTimer != nil {
						s.idleTimer.Stop()
						s.idleTimer = nil
					}
					s.mu.Unlock()
					m.sessionsMu.Unlock()
					return s, nil
				}
				delete(m.sessions, profile)
				delete(m.allSessions, s)
				m.sessionsMu.Unlock()
				_ = s.closeForced()
				continue
			}
			s, err := m.startSession(ctx, profile)
			if err != nil {
				m.sessionsMu.Unlock()
				return nil, err
			}
			s.mu.Lock()
			s.refs = 1
			s.mu.Unlock()
			m.sessions[profile] = s
			m.allSessions[s] = struct{}{}
			m.sessionsMu.Unlock()
			return s, nil
		}
	}

	m.sessionsMu.Lock()
	if m.closed.Load() {
		m.sessionsMu.Unlock()
		return nil, ErrClosed
	}
	m.sessionsMu.Unlock()
	s, err := m.startSession(ctx, "")
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.refs = 1
	s.mu.Unlock()
	m.sessionsMu.Lock()
	if m.closed.Load() {
		m.sessionsMu.Unlock()
		_ = s.close()
		return nil, ErrClosed
	}
	m.allSessions[s] = struct{}{}
	m.sessionsMu.Unlock()
	return s, nil
}

func (m *Manager) releaseSession(s *browserSession) {
	if s == nil {
		return
	}
	m.sessionsMu.Lock()
	if m.closed.Load() {
		m.sessionsMu.Unlock()
		return
	}
	s.mu.Lock()
	if s.refs > 0 {
		s.refs--
	}
	zero := s.refs == 0
	ephemeral := s.ephemeral
	if zero && !ephemeral {
		if s.idleTimer == nil {
			s.idleTimer = time.AfterFunc(m.idleTimeout, func() {
				m.evictIdle(s)
			})
		} else {
			s.idleTimer.Reset(m.idleTimeout)
		}
	}
	s.mu.Unlock()
	if zero && ephemeral {
		delete(m.allSessions, s)
		m.sessionsMu.Unlock()
		_ = s.close()
		return
	}
	m.sessionsMu.Unlock()
}

func (m *Manager) evictIdle(s *browserSession) {
	m.sessionsMu.Lock()
	if m.closed.Load() {
		m.sessionsMu.Unlock()
		return
	}
	s.mu.Lock()
	idle := s.refs == 0
	s.idleTimer = nil
	s.mu.Unlock()
	if !idle {
		m.sessionsMu.Unlock()
		return
	}
	if s.profileName != "" && m.sessions[s.profileName] == s {
		delete(m.sessions, s.profileName)
	}
	delete(m.allSessions, s)
	m.sessionsMu.Unlock()
	_ = s.close()
}
