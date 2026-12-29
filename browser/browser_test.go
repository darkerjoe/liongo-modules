// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/browser_test
// +----------------------------------------------------------------------
package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testChromePath(t *testing.T) string {
	t.Helper()
	if path := os.Getenv("LIONGO_BROWSER_PATH"); path != "" {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("LIONGO_BROWSER_PATH: %v", err)
		}
		return path
	}
	candidates := []string{
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		"/usr/bin/google-chrome",
		"/usr/bin/google-chrome-stable",
		"/usr/bin/chromium",
		"/usr/bin/chromium-browser",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	t.Skip("Chrome/Chromium not found; set LIONGO_BROWSER_PATH to run browser smoke tests")
	return ""
}

func newSmokeManager(t *testing.T, chrome string) *Manager {
	t.Helper()
	manager, err := NewManager(ManagerOptions{
		ExecutablePath: chrome,
		UserDataRoot:   t.TempDir(),
		Headless:       true,
		MaxWorkers:     1,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Errorf("Manager.Close: %v", err)
		}
	})
	return manager
}

func newSmokeServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<!doctype html>
<html>
<head><meta charset="utf-8"><title>Liongo Browser</title></head>
<body>
<h1 id="title">Hello</h1>
<input id="name" />
<button id="go" onclick="document.getElementById('result').textContent=document.getElementById('name').value">Go</button>
<div id="result"></div>
<input id="file" type="file" />
</body>
</html>`)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestManagerAcquireRelease(t *testing.T) {
	manager, err := NewManager(ManagerOptions{UserDataRoot: t.TempDir(), MaxWorkers: 1})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer manager.Close()

	worker, err := manager.Acquire(context.Background())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}

	waitCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := manager.Acquire(waitCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second Acquire error = %v, want context.DeadlineExceeded", err)
	}

	manager.Release(worker)
	if _, err := worker.NewContext(context.Background(), ContextOptions{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("NewContext after Release error = %v, want ErrClosed", err)
	}

	worker, err = manager.Acquire(context.Background())
	if err != nil {
		t.Fatalf("Acquire after Release: %v", err)
	}
	manager.Release(worker)
	manager.Release(worker) // idempotent

	if err := manager.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := manager.Acquire(context.Background()); !errors.Is(err, ErrClosed) {
		t.Fatalf("Acquire after Close error = %v, want ErrClosed", err)
	}
}

func TestNewManagerRejectsMissingExecutable(t *testing.T) {
	_, err := NewManager(ManagerOptions{ExecutablePath: filepath.Join(t.TempDir(), "missing-chrome")})
	if err == nil {
		t.Fatal("NewManager accepted a missing executable path")
	}
}

func TestManagerCloseRemovesTemporaryUserDataRoot(t *testing.T) {
	manager, err := NewManager(ManagerOptions{MaxWorkers: 1})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	root := manager.rootDir
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("temporary root was not created: %v", err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("temporary root still exists after Close: %v", err)
	}
}

func TestUploadRejectsDirectory(t *testing.T) {
	page := &Page{}
	err := page.Upload(context.Background(), "#file", []string{t.TempDir()})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error = %v, want ErrInvalidInput", err)
	}
}

func TestWorkerRejectsInvalidProfile(t *testing.T) {
	manager, err := NewManager(ManagerOptions{UserDataRoot: t.TempDir(), MaxWorkers: 1})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer manager.Close()

	worker, err := manager.Acquire(context.Background())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer manager.Release(worker)

	if _, err := worker.NewContext(context.Background(), ContextOptions{Profile: "../escape"}); !errors.Is(err, ErrInvalidProfile) {
		t.Fatalf("NewContext error = %v, want ErrInvalidProfile", err)
	}
}

func TestBrowserSmoke(t *testing.T) {
	chrome := testChromePath(t)
	manager := newSmokeManager(t, chrome)
	server := newSmokeServer(t)
	targetURL := server.URL + "/"

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	worker, err := manager.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer manager.Release(worker)

	context1, err := worker.NewContext(ctx, ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	page, err := context1.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}

	if err := page.Navigate(ctx, targetURL); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := page.WaitVisible(ctx, "#title", 5*time.Second); err != nil {
		t.Fatalf("WaitVisible: %v", err)
	}
	if got := page.URL(); got != targetURL {
		t.Fatalf("URL = %q, want %q", got, targetURL)
	}

	html, err := page.HTML(ctx)
	if err != nil {
		t.Fatalf("HTML: %v", err)
	}
	if !strings.Contains(html, "Liongo Browser") || !strings.Contains(html, "Hello") {
		t.Fatalf("HTML does not contain expected content: %s", html)
	}

	title, err := page.Eval(ctx, "document.title")
	if err != nil {
		t.Fatalf("Eval title: %v", err)
	}
	if title != "Liongo Browser" {
		t.Fatalf("title = %v, want Liongo Browser", title)
	}

	sum, err := page.Eval(ctx, "arguments[0] + arguments[1]", 2, 3)
	if err != nil {
		t.Fatalf("Eval with args: %v", err)
	}
	if value, ok := sum.(float64); !ok || value != 5 {
		t.Fatalf("sum = %#v, want float64(5)", sum)
	}

	if err := page.Fill(ctx, "#name", "World"); err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if err := page.Click(ctx, "#go"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	result, err := page.Eval(ctx, "document.getElementById('result').textContent")
	if err != nil {
		t.Fatalf("Eval result: %v", err)
	}
	if result != "World" {
		t.Fatalf("result = %v, want World", result)
	}

	uploadPath := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(uploadPath, []byte("upload"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := page.Upload(ctx, "#file", []string{uploadPath}); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	fileName, err := page.Eval(ctx, "document.getElementById('file').files[0].name")
	if err != nil {
		t.Fatalf("Eval uploaded file: %v", err)
	}
	if fileName != "upload.txt" {
		t.Fatalf("uploaded file = %v, want upload.txt", fileName)
	}

	screenshot, err := page.Screenshot(ctx)
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	if !bytes.HasPrefix(screenshot, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		t.Fatalf("Screenshot did not return PNG bytes")
	}

	page2, err := context1.NewPage(ctx)
	if err != nil {
		t.Fatalf("second NewPage: %v", err)
	}
	if err := page2.Navigate(ctx, targetURL); err != nil {
		t.Fatalf("second Navigate: %v", err)
	}
	if err := page2.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := page.Close(); err != nil {
		t.Fatalf("Close page: %v", err)
	}
	if err := context1.Close(); err != nil {
		t.Fatalf("Close context: %v", err)
	}
}

func TestContextAllowsNewPageAfterClosingLastPage(t *testing.T) {
	chrome := testChromePath(t)
	manager := newSmokeManager(t, chrome)
	server := newSmokeServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	worker, err := manager.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer manager.Release(worker)

	browserCtx, err := worker.NewContext(ctx, ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	page, err := browserCtx.NewPage(ctx)
	if err != nil {
		t.Fatalf("first NewPage: %v", err)
	}
	if err := page.Navigate(ctx, server.URL+"/"); err != nil {
		t.Fatalf("first Navigate: %v", err)
	}
	if err := page.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}

	next, err := browserCtx.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage after closing the only page: %v", err)
	}
	if err := next.Navigate(ctx, server.URL+"/"); err != nil {
		t.Fatalf("next Navigate: %v", err)
	}
	if err := browserCtx.Close(); err != nil {
		t.Fatalf("Close context: %v", err)
	}
}

func TestManagerEvictsIdleSession(t *testing.T) {
	chrome := testChromePath(t)
	root, err := os.MkdirTemp("", "liongo-idle-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() {
		for i := 0; i < 20; i++ {
			if removeErr := os.RemoveAll(root); removeErr == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	manager, err := NewManager(ManagerOptions{
		ExecutablePath: chrome,
		UserDataRoot:   root,
		Headless:       true,
		MaxWorkers:     1,
		IdleTimeout:    150 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer manager.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	worker, err := manager.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer manager.Release(worker)

	browserCtx, err := worker.NewContext(ctx, ContextOptions{Profile: "idle-profile"})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	session := browserCtx.session
	if err := browserCtx.Close(); err != nil {
		t.Fatalf("Context.Close: %v", err)
	}

	manager.sessionsMu.Lock()
	_, retained := manager.sessions["idle-profile"]
	manager.sessionsMu.Unlock()
	if !retained {
		t.Fatal("idle session disappeared immediately instead of being retained until idle timeout")
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if session.isClosed() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !session.isClosed() {
		t.Fatal("idle session was not evicted")
	}
	manager.sessionsMu.Lock()
	_, retained = manager.sessions["idle-profile"]
	manager.sessionsMu.Unlock()
	if retained {
		t.Fatal("evicted session still present in Manager pool")
	}
}

func TestPagePoolReusesPages(t *testing.T) {
	chrome := testChromePath(t)
	manager := newSmokeManager(t, chrome)
	server := newSmokeServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	worker, err := manager.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer manager.Release(worker)
	browserCtx, err := worker.NewContext(ctx, ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	defer browserCtx.Close()

	first, err := browserCtx.NewPage(ctx)
	if err != nil {
		t.Fatalf("first NewPage: %v", err)
	}
	if err := first.Navigate(ctx, server.URL+"/"); err != nil {
		t.Fatalf("first Navigate: %v", err)
	}
	rodPage := first.page
	if err := first.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	second, err := browserCtx.NewPage(ctx)
	if err != nil {
		t.Fatalf("second NewPage: %v", err)
	}
	if second.page != rodPage {
		t.Fatal("closed page was not returned to the session page pool")
	}
	if err := second.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestManagerRestartsCrashedSession(t *testing.T) {
	chrome := testChromePath(t)
	manager := newSmokeManager(t, chrome)
	server := newSmokeServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	worker, err := manager.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer manager.Release(worker)

	first, err := worker.NewContext(ctx, ContextOptions{Profile: "crash-profile"})
	if err != nil {
		t.Fatalf("first NewContext: %v", err)
	}
	firstSession := first.session
	// Simulate a browser crash by killing the launcher process. Do not use
	// browser.Close() here: it is an uncontexted CDP call and can block until
	// the test's context deadline when the browser is already unresponsive.
	firstSession.launcher.Kill()
	_ = first.Close()

	// Browser shutdown is asynchronous; wait until the manager can observe it.
	deadline := time.Now().Add(5 * time.Second)
	for firstSession.healthy() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if firstSession.healthy() {
		t.Fatal("crashed session still reported healthy")
	}

	second, err := worker.NewContext(ctx, ContextOptions{Profile: "crash-profile"})
	if err != nil {
		t.Fatalf("NewContext after crash: %v", err)
	}
	defer second.Close()
	if second.session == firstSession {
		t.Fatal("Manager reused the crashed session instead of restarting it")
	}
	page, err := second.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage after restart: %v", err)
	}
	if err := page.Navigate(ctx, server.URL+"/"); err != nil {
		t.Fatalf("Navigate after restart: %v", err)
	}
	if err := page.Close(); err != nil {
		t.Fatalf("Close page after restart: %v", err)
	}
}

func TestContextPersistentProfile(t *testing.T) {
	chrome := testChromePath(t)
	manager := newSmokeManager(t, chrome)
	server := newSmokeServer(t)
	targetURL := server.URL + "/"

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	worker, err := manager.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer manager.Release(worker)

	context1, err := worker.NewContext(ctx, ContextOptions{Profile: "smoke-profile"})
	if err != nil {
		t.Fatalf("first NewContext: %v", err)
	}
	page, err := context1.NewPage(ctx)
	if err != nil {
		t.Fatalf("first NewPage: %v", err)
	}
	if err := page.Navigate(ctx, targetURL); err != nil {
		t.Fatalf("first Navigate: %v", err)
	}
	if _, err := page.Eval(ctx, "localStorage.setItem('liongo','persisted'); true"); err != nil {
		t.Fatalf("set localStorage: %v", err)
	}

	context2, err := worker.NewContext(ctx, ContextOptions{Profile: "smoke-profile"})
	if err != nil {
		t.Fatalf("second same-profile NewContext: %v", err)
	}
	if context1.session != context2.session {
		t.Fatal("same-profile contexts did not share the browser session")
	}
	page2, err := context2.NewPage(ctx)
	if err != nil {
		t.Fatalf("second NewPage: %v", err)
	}
	if err := page2.Navigate(ctx, targetURL); err != nil {
		t.Fatalf("second Navigate: %v", err)
	}
	value, err := page2.Eval(ctx, "localStorage.getItem('liongo')")
	if err != nil {
		t.Fatalf("get localStorage: %v", err)
	}
	if value != "persisted" {
		t.Fatalf("persistent profile value = %v, want persisted", value)
	}
	if err := context2.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := context1.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}

	context3, err := worker.NewContext(ctx, ContextOptions{Profile: "smoke-profile"})
	if err != nil {
		t.Fatalf("third NewContext: %v", err)
	}
	page3, err := context3.NewPage(ctx)
	if err != nil {
		t.Fatalf("third NewPage: %v", err)
	}
	if err := page3.Navigate(ctx, targetURL); err != nil {
		t.Fatalf("third Navigate: %v", err)
	}
	value, err = page3.Eval(ctx, "localStorage.getItem('liongo')")
	if err != nil {
		t.Fatalf("get localStorage after reopen: %v", err)
	}
	if value != "persisted" {
		t.Fatalf("reopened persistent profile value = %v, want persisted", value)
	}
	if err := context3.Close(); err != nil {
		t.Fatalf("third Close: %v", err)
	}
}
