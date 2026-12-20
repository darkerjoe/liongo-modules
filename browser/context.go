package browser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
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

	browser  *rod.Browser
	launcher *launcher.Launcher

	profileDir  string
	profileName string
	ephemeral   bool

	mu     sync.Mutex
	pages  map[*Page]struct{}
	closed bool

	closeOnce sync.Once
	closeErr  error
}

type rodDiscardLogger struct{}

func (rodDiscardLogger) Println(...any) {}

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

	browser, l, err := startBrowser(ctx, manager, profileDir)
	if err != nil {
		cleanup()
		return nil, err
	}

	return &Context{
		worker:      w,
		manager:     manager,
		logger:      w.logger,
		browser:     browser,
		launcher:    l,
		profileDir:  profileDir,
		profileName: profileName,
		ephemeral:   ephemeral,
		pages:       make(map[*Page]struct{}),
	}, nil
}

func startBrowser(ctx context.Context, manager *Manager, profileDir string) (*rod.Browser, *launcher.Launcher, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	l := launcher.New().
		UserDataDir(profileDir).
		Headless(manager.opts.Headless).
		NoSandbox(manager.opts.NoSandbox).
		Logger(io.Discard)

	switch {
	case manager.executablePath != "":
		l.Bin(manager.executablePath)
	case !manager.opts.AutoDownloadBrowser:
		path, ok := launcher.LookPath()
		if !ok {
			return nil, nil, errors.New("browser: Chrome/Chromium not found; set ExecutablePath or LIONGO_BROWSER_PATH, or enable AutoDownloadBrowser")
		}
		l.Bin(path)
	}

	url, err := l.Context(ctx).Launch()
	if err != nil {
		l.Kill()
		return nil, nil, fmt.Errorf("browser: start browser: %w", err)
	}
	browser := rod.New().ControlURL(url).NoDefaultDevice().Logger(rodDiscardLogger{})
	if err := browser.Connect(); err != nil {
		l.Kill()
		return nil, nil, fmt.Errorf("browser: connect browser: %w", err)
	}
	return browser, l, nil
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

	rodPage, err := c.browser.Context(ctx).Page(proto.TargetCreateTarget{})
	if err != nil {
		return nil, fmt.Errorf("browser: create page: %w", err)
	}
	page := &Page{page: rodPage, owner: c}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = rodPage.Close()
		return nil, ErrClosed
	}
	if c.pages == nil {
		c.pages = make(map[*Page]struct{})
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

		for _, page := range pages {
			page.markClosed()
		}
		var errs []error
		if err := c.closeBrowser(); err != nil {
			errs = append(errs, err)
		}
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

func (c *Context) closeBrowser() error {
	if c.browser == nil {
		return nil
	}
	closeCtx, cancel := context.WithTimeout(context.Background(), closeBrowserTimeout)
	defer cancel()

	err := c.browser.Context(closeCtx).Close()
	if c.launcher != nil {
		// Cleanup waits for the browser process and removes its user data dir.
		// For persistent profiles, clear the flag first so Cleanup only waits.
		if !c.ephemeral {
			c.launcher.UserDataDir("")
		}
		done := make(chan struct{})
		go func() {
			c.launcher.Cleanup()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(closeBrowserTimeout):
			c.launcher.Kill()
			<-done
		}
	}
	if err != nil {
		return fmt.Errorf("browser: close browser: %w", err)
	}
	return nil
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
	defer c.mu.Unlock()
	return c.closed
}
