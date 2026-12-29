// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/session
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

// browserSession is a long-lived browser process owned by the Manager. Public
// Contexts are leases on a session; persistent Profile sessions are shared and
// reused until idle timeout or Manager.Close.
type browserSession struct {
	manager *Manager

	browser  *rod.Browser
	launcher *launcher.Launcher

	profileDir  string
	profileName string
	ephemeral   bool

	mu         sync.Mutex
	refs       int
	idleTimer  *time.Timer
	closed     bool
	pagePool   []*rod.Page
	downloadMu sync.Mutex

	closeOnce sync.Once
	closeErr  error
}

type rodDiscardLogger struct{}

func (rodDiscardLogger) Println(...any) {}

func (m *Manager) startSession(ctx context.Context, profile string) (*browserSession, error) {
	if profile != "" && !validProfileName(profile) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidProfile, profile)
	}

	var profileDir, profileName string
	ephemeral := false
	if profile == "" {
		dir, err := os.MkdirTemp(m.rootDir, "context-")
		if err != nil {
			return nil, fmt.Errorf("browser: create temporary context directory: %w", err)
		}
		profileDir = dir
		ephemeral = true
	} else {
		profileName = profile
		profileDir = filepath.Join(m.rootDir, "profiles", profile)
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			return nil, fmt.Errorf("browser: create profile directory: %w", err)
		}
	}

	browser, l, err := startBrowser(ctx, m, profileDir)
	if err != nil {
		if ephemeral {
			_ = os.RemoveAll(profileDir)
		}
		return nil, err
	}
	return &browserSession{
		manager:     m,
		browser:     browser,
		launcher:    l,
		profileDir:  profileDir,
		profileName: profileName,
		ephemeral:   ephemeral,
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

func (s *browserSession) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *browserSession) healthy() bool {
	if s.browser == nil || s.isClosed() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := s.browser.Context(ctx).Version()
	return err == nil
}

func (s *browserSession) newPage(ctx context.Context) (*rod.Page, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, ErrClosed
	}
	if n := len(s.pagePool); n > 0 {
		page := s.pagePool[n-1]
		s.pagePool = s.pagePool[:n-1]
		s.mu.Unlock()
		return page, nil
	}
	s.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Create the Page against the long-lived browser context. Operations on the
	// Page use a per-call context, so canceling one Run must not invalidate a
	// pooled Page or the session's browser.
	page, err := s.browser.Page(proto.TargetCreateTarget{})
	if err != nil {
		return nil, fmt.Errorf("browser: create page: %w", err)
	}
	if err := ctx.Err(); err != nil {
		_ = page.Close()
		return nil, err
	}
	if s.isClosed() {
		_ = page.Close()
		return nil, ErrClosed
	}
	return page, nil
}

func (s *browserSession) releasePage(page *rod.Page) {
	if page == nil {
		return
	}
	if s.isClosed() {
		_ = page.Close()
		return
	}
	resetCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resetPage := page.Context(resetCtx)
	wait := resetPage.EachEvent(func(e *proto.PageJavascriptDialogOpening) {
		// A pooled page may have unsaved form state and a beforeunload
		// handler. Accept the dialog so releasing the page cannot block.
		_ = proto.PageHandleJavaScriptDialog{Accept: true}.Call(resetPage)
	})
	go wait()
	time.Sleep(10 * time.Millisecond)
	err := resetPage.Navigate("about:blank")
	if err == nil {
		err = resetPage.WaitLoad()
	}
	if err != nil {
		// The reset failed (for example the tab navigated concurrently or a
		// dialog still blocked it). Do not leave the tab in limbo: try to
		// dismiss an open dialog and close it with an independent deadline.
		_ = proto.PageHandleJavaScriptDialog{Accept: true}.Call(page)
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 3*time.Second)
		closePage := page.Context(closeCtx)
		closeWait := closePage.EachEvent(func(e *proto.PageJavascriptDialogOpening) {
			_ = proto.PageHandleJavaScriptDialog{Accept: true}.Call(closePage)
		})
		go closeWait()
		time.Sleep(10 * time.Millisecond)
		_ = closePage.Close()
		closeCancel()
		return
	}
	cancel()

	s.mu.Lock()
	if !s.closed && len(s.pagePool) < s.manager.pagePoolSize {
		s.pagePool = append(s.pagePool, page)
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	_ = page.Close()
}

func (s *browserSession) close() error {
	return s.closeWithMode(false)
}

// closeForced skips the graceful CDP close and kills the launcher process tree.
// Managers use it when a session is already known to be unhealthy; waiting for
// a dead browser's graceful close can otherwise hold a persistent Profile while
// the replacement session starts.
func (s *browserSession) closeForced() error {
	return s.closeWithMode(true)
}

func (s *browserSession) closeWithMode(force bool) error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		pages := s.pagePool
		s.pagePool = nil
		if s.idleTimer != nil {
			s.idleTimer.Stop()
			s.idleTimer = nil
		}
		s.mu.Unlock()

		var errs []error
		for _, page := range pages {
			if err := page.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		if err := s.closeBrowser(force); err != nil {
			errs = append(errs, err)
		}
		if s.ephemeral {
			if err := os.RemoveAll(s.profileDir); err != nil {
				errs = append(errs, fmt.Errorf("browser: remove temporary profile: %w", err))
			}
		}
		s.closeErr = errors.Join(errs...)
	})
	return s.closeErr
}

func (s *browserSession) closeBrowser(force bool) error {
	var errs []error
	if s.browser != nil && !force {
		closeCtx, cancel := context.WithTimeout(context.Background(), closeBrowserTimeout)
		err := s.browser.Context(closeCtx).Close()
		cancel()
		if err != nil {
			errs = append(errs, fmt.Errorf("browser: close browser: %w", err))
		}
	}
	if s.launcher != nil {
		// Cleanup waits for the browser process and removes its user data dir.
		// For persistent profiles, clear the flag first so Cleanup only waits.
		if !s.ephemeral {
			s.launcher.UserDataDir("")
		}
		if force {
			s.launcher.Kill()
		}
		done := make(chan struct{})
		go func() {
			s.launcher.Cleanup()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(closeBrowserTimeout):
			s.launcher.Kill()
			select {
			case <-done:
			case <-time.After(closeBrowserTimeout):
				errs = append(errs, errors.New("browser: close browser: launcher cleanup timed out"))
			}
		}
	}
	return errors.Join(errs...)
}
