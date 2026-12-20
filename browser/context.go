package browser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

// ContextOptions configures a browsing context.
type ContextOptions struct {
	// Profile empty: an ephemeral browser process and temporary profile.
	// Non-empty: a persistent profile under the Manager's UserDataRoot.
	Profile string
}

// Context is an isolated browsing context. It owns one browser process and
// hosts one or more Pages.
type Context struct {
	worker  *Worker
	manager *Manager
	logger  *slog.Logger

	allocCancel context.CancelFunc
	browserCtx  context.Context

	profileDir  string
	profileName string
	ephemeral   bool

	firstTargetID target.ID
	firstPageUsed bool

	mu     sync.Mutex
	pages  map[*Page]struct{}
	closed bool

	closeOnce sync.Once
	closeErr  error
}

func (w *Worker) startContext(ctx context.Context, opts ContextOptions) (*Context, error) {
	manager := w.manager

	var profileDir, profileName string
	ephemeral := false
	if opts.Profile == "" {
		dir, err := os.MkdirTemp(manager.rootDir, "context-")
		if err != nil {
			return nil, fmt.Errorf("browser: create temporary context directory: %w", err)
		}
		profileDir = dir
		ephemeral = true
	} else {
		if !validProfileName(opts.Profile) {
			return nil, fmt.Errorf("%w: %q", ErrInvalidProfile, opts.Profile)
		}
		if err := manager.claimProfile(opts.Profile); err != nil {
			return nil, err
		}
		profileName = opts.Profile
		profileDir = filepath.Join(manager.rootDir, "profiles", opts.Profile)
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			manager.releaseProfile(profileName)
			return nil, fmt.Errorf("browser: create profile directory: %w", err)
		}
	}

	cleanup := func() {
		if ephemeral {
			_ = os.RemoveAll(profileDir)
		}
		if profileName != "" {
			manager.releaseProfile(profileName)
		}
	}

	allocOpts := append([]chromedp.ExecAllocatorOption(nil), manager.allocOpts...)
	allocOpts = append(allocOpts, chromedp.UserDataDir(profileDir))
	allocCtx, allocCancel := chromedp.NewExecAllocator(context.Background(), allocOpts...)
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	if err := runStartup(ctx, browserCtx); err != nil {
		browserCancel()
		allocCancel()
		cleanup()
		return nil, fmt.Errorf("browser: start browser: %w", err)
	}

	info := chromedp.FromContext(browserCtx)
	if info == nil || info.Target == nil {
		browserCancel()
		allocCancel()
		cleanup()
		return nil, errors.New("browser: browser started without an initial target")
	}

	return &Context{
		worker:        w,
		manager:       manager,
		logger:        w.logger,
		allocCancel:   allocCancel,
		browserCtx:    browserCtx,
		profileDir:    profileDir,
		profileName:   profileName,
		ephemeral:     ephemeral,
		firstTargetID: info.Target.TargetID,
		pages:         make(map[*Page]struct{}),
	}, nil
}

// NewPage opens a page in this context. The first page reuses the browser's
// initial target; later pages open new tabs in the same browser process.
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
	if !c.firstPageUsed {
		c.firstPageUsed = true
		page := &Page{
			ctx:      c.browserCtx,
			targetID: c.firstTargetID,
			owner:    c,
			first:    true,
		}
		c.pages[page] = struct{}{}
		c.mu.Unlock()
		return page, nil
	}
	c.mu.Unlock()

	pageCtx, pageCancel := chromedp.NewContext(c.browserCtx, chromedp.WithNewWindow(false))
	if err := runStartup(ctx, pageCtx); err != nil {
		pageCancel()
		return nil, fmt.Errorf("browser: create page: %w", err)
	}
	page := &Page{ctx: pageCtx, owner: c}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = page.Close()
		return nil, ErrClosed
	}
	c.pages[page] = struct{}{}
	c.mu.Unlock()
	return page, nil
}

// Close disposes the Context, its Pages, and its browser process. Persistent
// profiles are kept on disk; ephemeral profiles are removed. It is idempotent.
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

		// Closing the browser process disposes all of its tabs. Mark pages
		// closed locally first so their Close remains idempotent and does not
		// race with (or outlive) the browser process.
		for _, page := range pages {
			page.markClosed()
		}
		var errs []error
		if err := closeChromeContext(c.browserCtx); err != nil {
			errs = append(errs, err)
		}
		c.allocCancel()
		if c.ephemeral {
			if err := os.RemoveAll(c.profileDir); err != nil {
				errs = append(errs, fmt.Errorf("browser: remove temporary profile: %w", err))
			}
		}
		if c.profileName != "" {
			c.manager.releaseProfile(c.profileName)
		}
		c.worker.removeContext(c)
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
