// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/worker
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"errors"
	"log/slog"
	"sync"
)

// Worker hosts Contexts for one acquired slot.
type Worker struct {
	manager *Manager
	logger  *slog.Logger

	mu       sync.Mutex
	contexts map[*Context]struct{}
	closed   bool
	released bool

	closeOnce sync.Once
	closeErr  error
}

func newWorker(m *Manager) *Worker {
	return &Worker{
		manager:  m,
		logger:   m.logger,
		contexts: make(map[*Context]struct{}),
	}
}

// NewContext creates an isolated browsing context. Each Context owns its
// browser process and user data directory.
func (w *Worker) NewContext(ctx context.Context, opts ContextOptions) (*Context, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w.mu.Lock()
	if w.closed || w.manager.closed.Load() {
		w.mu.Unlock()
		return nil, ErrClosed
	}
	w.mu.Unlock()

	c, err := w.startContext(ctx, opts)
	if err != nil {
		return nil, err
	}

	w.mu.Lock()
	if w.closed || w.manager.closed.Load() {
		w.mu.Unlock()
		_ = c.Close()
		return nil, ErrClosed
	}
	if w.contexts == nil {
		w.contexts = make(map[*Context]struct{})
	}
	w.contexts[c] = struct{}{}
	w.mu.Unlock()
	w.logger.Debug("browser: context created")
	return c, nil
}

// Close closes the Worker and all of its Contexts. It is idempotent.
func (w *Worker) Close() error {
	w.closeOnce.Do(func() {
		w.mu.Lock()
		w.closed = true
		contexts := make([]*Context, 0, len(w.contexts))
		for c := range w.contexts {
			contexts = append(contexts, c)
		}
		w.contexts = nil
		w.mu.Unlock()

		var errs []error
		for _, c := range contexts {
			if err := c.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		w.closeErr = errors.Join(errs...)
	})
	return w.closeErr
}

func (w *Worker) removeContext(c *Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.contexts != nil {
		delete(w.contexts, c)
	}
}

func (w *Worker) markReleased() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.released {
		return false
	}
	w.released = true
	return true
}
