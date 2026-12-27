// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/context
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
)

// ContextOptions configures a browsing context.
type ContextOptions struct {
	// Profile empty: an ephemeral browser process and temporary profile.
	// Non-empty: a persistent profile under the Manager's UserDataRoot.
	Profile string
}

// Context is a lease on a browser session. Persistent Profiles share one
// session across Contexts; ephemeral Profiles get a private session.
type Context struct {
	worker  *Worker
	manager *Manager
	logger  *slog.Logger
	session *browserSession

	mu     sync.Mutex
	pages  map[*Page]struct{}
	closed bool

	closeOnce sync.Once
	closeErr  error
}

func (w *Worker) startContext(ctx context.Context, opts ContextOptions) (*Context, error) {
	manager := w.manager
	session, err := manager.acquireSession(ctx, opts.Profile)
	if err != nil {
		return nil, err
	}
	return &Context{
		worker:  w,
		manager: manager,
		logger:  w.logger,
		session: session,
		pages:   make(map[*Page]struct{}),
	}, nil
}

// NewPage opens a page in this context.
func (c *Context) NewPage(ctx context.Context) (*Page, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, ErrClosed
	}
	c.mu.Unlock()
	if c.session == nil || c.session.isClosed() {
		return nil, ErrClosed
	}

	rodPage, err := c.session.newPage(ctx)
	if err != nil {
		return nil, err
	}
	page := &Page{page: rodPage, owner: c, session: c.session}

	c.mu.Lock()
	if c.closed || c.session.isClosed() {
		c.mu.Unlock()
		_ = page.Close()
		return nil, ErrClosed
	}
	if c.pages == nil {
		c.pages = make(map[*Page]struct{})
	}
	c.pages[page] = struct{}{}
	c.mu.Unlock()
	return page, nil
}

// Close disposes the Context lease, its Pages, and releases the browser
// session. Persistent Profiles remain in the Manager pool; ephemeral Profiles
// close immediately. It is idempotent.
func (c *Context) Close() error {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		pages := make([]*Page, 0, len(c.pages))
		for page := range c.pages {
			pages = append(pages, page)
		}
		c.pages = nil
		c.mu.Unlock()

		var errs []error
		for _, page := range pages {
			if err := page.Close(); err != nil && !errors.Is(err, ErrClosed) {
				errs = append(errs, err)
			}
		}
		if c.session != nil {
			c.manager.releaseSession(c.session)
		}
		if c.worker != nil {
			c.worker.removeContext(c)
		}
		if c.logger != nil {
			c.logger.Debug("browser: context closed")
		}
		c.closeErr = errors.Join(errs...)
	})
	return c.closeErr
}

func (c *Context) removePage(page *Page) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pages != nil {
		delete(c.pages, page)
	}
}

func (c *Context) isClosed() bool {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	return closed || c.session == nil || c.session.isClosed()
}

func (c *Context) String() string {
	if c.session != nil && c.session.profileName != "" {
		return fmt.Sprintf("browser.Context(profile=%q)", c.session.profileName)
	}
	return "browser.Context(ephemeral)"
}
