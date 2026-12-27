// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/extensions_test
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
)

func newFeatureServer(t *testing.T) *httptest.Server {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/form":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><body>
<input id="kinput" />
<div id="editor" contenteditable="true"></div>
<script>
document.getElementById('kinput').addEventListener('keydown', function (e) { window.__key = e.key; });
</script>
</body></html>`)
		case "/frame":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><body><iframe id="fr" src="/frame-inner"></iframe></body></html>`)
		case "/frame-inner":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><body>
<input id="fi" />
<button id="fb" onclick="document.getElementById('fo').textContent=document.getElementById('fi').value">Go</button>
<div id="fo"></div>
</body></html>`)
		case "/shadow":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><body><div id="host"></div>
<script>
const root = document.getElementById('host').attachShadow({mode: 'open'});
root.innerHTML = '<input id="si"><button id="sb">Go</button><div id="so"></div>';
root.getElementById('sb').addEventListener('click', function () {
  root.getElementById('so').textContent = root.getElementById('si').value;
});
</script></body></html>`)
		case "/drop":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><body>
<div id="drop" style="width:240px;height:120px;border:1px solid black">drop here</div>
<script>
window.__dropped = [];
for (const name of ['dragenter', 'dragover', 'drop']) {
  document.getElementById('drop').addEventListener(name, function (e) {
    e.preventDefault();
    if (name === 'drop') {
      window.__dropped = Array.from(e.dataTransfer.files).map(function (f) { return f.name; });
    }
  });
}
</script></body></html>`)
		case "/download-page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><body><a id="dl" href="/file" download>download</a></body></html>`)
		case "/file":
			w.Header().Set("Content-Disposition", `attachment; filename="hello.txt"`)
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprint(w, "hello download")
		case "/net-page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><body><div id="net-result"></div>
<script>
fetch('/api').then(r => r.text()).then(t => { document.getElementById('net-result').textContent = t; });
</script></body></html>`)
		case "/api":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
		case "/blocked":
			fmt.Fprint(w, "blocked")
		default:
			http.NotFound(w, r)
		}
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func newFeaturePage(t *testing.T) (*Manager, *Context, *Page) {
	t.Helper()
	manager := newSmokeManager(t, testChromePath(t))
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	worker, err := manager.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	t.Cleanup(func() { manager.Release(worker) })
	browserCtx, err := worker.NewContext(ctx, ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	t.Cleanup(func() { _ = browserCtx.Close() })
	page, err := browserCtx.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	t.Cleanup(func() { _ = page.Close() })
	return manager, browserCtx, page
}

func TestKeyboardInputAndShortcuts(t *testing.T) {
	server := newFeatureServer(t)
	_, _, page := newFeaturePage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := page.Navigate(ctx, server.URL+"/form"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := page.Type(ctx, "#kinput", "Hello"); err != nil {
		t.Fatalf("Type input: %v", err)
	}
	value, err := page.Eval(ctx, "document.getElementById('kinput').value")
	if err != nil {
		t.Fatalf("read input: %v", err)
	}
	if value != "Hello" {
		t.Fatalf("input value = %v, want Hello", value)
	}
	if err := page.Press(ctx, "#kinput", "Enter"); err != nil {
		t.Fatalf("Press Enter: %v", err)
	}
	key, err := page.Eval(ctx, "window.__key")
	if err != nil {
		t.Fatalf("read key: %v", err)
	}
	if key != "Enter" {
		t.Fatalf("keydown key = %v, want Enter", key)
	}
	if err := page.Type(ctx, "#editor", "富文本 text"); err != nil {
		t.Fatalf("Type contenteditable: %v", err)
	}
	editor, err := page.Eval(ctx, "document.getElementById('editor').textContent")
	if err != nil {
		t.Fatalf("read editor: %v", err)
	}
	if editor != "富文本 text" {
		t.Fatalf("editor text = %q, want %q", editor, "富文本 text")
	}
	if err := page.Press(ctx, "#kinput", "Control+A"); err != nil {
		t.Fatalf("Press Control+A: %v", err)
	}
	if err := page.Press(ctx, "#kinput", "Backspace"); err != nil {
		t.Fatalf("Press Backspace: %v", err)
	}
	value, err = page.Eval(ctx, "document.getElementById('kinput').value")
	if err != nil {
		t.Fatalf("read cleared input: %v", err)
	}
	if value != "" {
		t.Fatalf("cleared input value = %v, want empty", value)
	}
}

func TestFrameAndShadowRegions(t *testing.T) {
	server := newFeatureServer(t)
	_, _, page := newFeaturePage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := page.Navigate(ctx, server.URL+"/frame"); err != nil {
		t.Fatalf("Navigate frame page: %v", err)
	}
	frame, err := page.Frame(ctx, "#fr")
	if err != nil {
		t.Fatalf("Frame: %v", err)
	}
	if err := frame.WaitVisible(ctx, "#fi", 5*time.Second); err != nil {
		t.Fatalf("frame WaitVisible: %v", err)
	}
	if err := frame.Fill(ctx, "#fi", "frame-value"); err != nil {
		t.Fatalf("frame Fill: %v", err)
	}
	if err := frame.Click(ctx, "#fb"); err != nil {
		t.Fatalf("frame Click: %v", err)
	}
	result, err := frame.Eval(ctx, "document.getElementById('fo').textContent")
	if err != nil {
		t.Fatalf("frame Eval: %v", err)
	}
	if result != "frame-value" {
		t.Fatalf("frame result = %v, want frame-value", result)
	}

	if err := page.Navigate(ctx, server.URL+"/shadow"); err != nil {
		t.Fatalf("Navigate shadow page: %v", err)
	}
	shadow, err := page.Shadow(ctx, "#host")
	if err != nil {
		t.Fatalf("Shadow: %v", err)
	}
	if err := shadow.Fill(ctx, "#si", "shadow-value"); err != nil {
		t.Fatalf("shadow Fill: %v", err)
	}
	if err := shadow.Click(ctx, "#sb"); err != nil {
		t.Fatalf("shadow Click: %v", err)
	}
	result, err = shadow.Eval(ctx, "this.getElementById('so').textContent")
	if err != nil {
		t.Fatalf("shadow Eval: %v", err)
	}
	if result != "shadow-value" {
		t.Fatalf("shadow result = %v, want shadow-value", result)
	}
}

func TestCookiesAndStorage(t *testing.T) {
	server := newFeatureServer(t)
	_, _, page := newFeaturePage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := page.Navigate(ctx, server.URL+"/form"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}

	want := map[string]string{"alpha": "1", "beta": "two"}
	if err := page.SetLocalStorage(ctx, want); err != nil {
		t.Fatalf("SetLocalStorage: %v", err)
	}
	got, err := page.LocalStorage(ctx)
	if err != nil {
		t.Fatalf("LocalStorage: %v", err)
	}
	if got["alpha"] != "1" || got["beta"] != "two" || len(got) != 2 {
		t.Fatalf("localStorage = %v, want %v", got, want)
	}
	if err := page.ClearLocalStorage(ctx); err != nil {
		t.Fatalf("ClearLocalStorage: %v", err)
	}
	got, err = page.LocalStorage(ctx)
	if err != nil || len(got) != 0 {
		t.Fatalf("localStorage after clear = %v, err = %v", got, err)
	}

	if err := page.SetSessionStorage(ctx, map[string]string{"session": "yes"}); err != nil {
		t.Fatalf("SetSessionStorage: %v", err)
	}
	items, err := page.SessionStorage(ctx)
	if err != nil {
		t.Fatalf("SessionStorage: %v", err)
	}
	if items["session"] != "yes" {
		t.Fatalf("sessionStorage = %v, want session=yes", items)
	}
	if err := page.ClearSessionStorage(ctx); err != nil {
		t.Fatalf("ClearSessionStorage: %v", err)
	}

	if err := page.SetCookies(ctx, []workflow.Cookie{{
		Name:  "liongo_cookie",
		Value: "cookie-value",
		URL:   server.URL + "/",
		Path:  "/",
	}}); err != nil {
		t.Fatalf("SetCookies: %v", err)
	}
	cookies, err := page.Cookies(ctx, []string{server.URL + "/"})
	if err != nil {
		t.Fatalf("Cookies: %v", err)
	}
	found := false
	for _, c := range cookies {
		if c.Name == "liongo_cookie" && c.Value == "cookie-value" {
			found = true
		}
	}
	if !found {
		t.Fatalf("cookie not found in %v", cookies)
	}
	if err := page.ClearCookies(ctx); err != nil {
		t.Fatalf("ClearCookies: %v", err)
	}
	cookies, err = page.Cookies(ctx, []string{server.URL + "/"})
	if err != nil {
		t.Fatalf("Cookies after clear: %v", err)
	}
	if len(cookies) != 0 {
		t.Fatalf("cookies after clear = %v, want empty", cookies)
	}
}

func TestDropFiles(t *testing.T) {
	server := newFeatureServer(t)
	_, _, page := newFeaturePage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := page.Navigate(ctx, server.URL+"/drop"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	file := filepath.Join(t.TempDir(), "drop.txt")
	if err := os.WriteFile(file, []byte("drop"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := page.DropFiles(ctx, "#drop", []string{file}); err != nil {
		t.Fatalf("DropFiles: %v", err)
	}
	raw, err := page.Eval(ctx, "JSON.stringify(window.__dropped)")
	if err != nil {
		t.Fatalf("read dropped: %v", err)
	}
	if raw != `["drop.txt"]` {
		t.Fatalf("dropped files = %v, want [drop.txt]", raw)
	}
}

func TestDownload(t *testing.T) {
	server := newFeatureServer(t)
	_, _, page := newFeaturePage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := page.Navigate(ctx, server.URL+"/download-page"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	downloaded, err := page.Download(ctx, "#dl", t.TempDir())
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	data, err := os.ReadFile(downloaded.Path)
	if err != nil {
		t.Fatalf("ReadFile(%q): %v", downloaded.Path, err)
	}
	if string(data) != "hello download" {
		t.Fatalf("downloaded body = %q, want hello download", data)
	}
	if downloaded.SuggestedFilename != "hello.txt" {
		t.Fatalf("SuggestedFilename = %q, want hello.txt", downloaded.SuggestedFilename)
	}
}

func TestObserveNetwork(t *testing.T) {
	server := newFeatureServer(t)
	_, _, page := newFeaturePage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	var mu sync.Mutex
	var events []workflow.NetworkEvent
	stop, err := page.ObserveNetwork(ctx, func(event workflow.NetworkEvent) {
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("ObserveNetwork: %v", err)
	}
	defer stop()
	if err := page.Navigate(ctx, server.URL+"/net-page"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := page.WaitVisible(ctx, "#net-result", 5*time.Second); err != nil {
		t.Fatalf("WaitVisible: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		found := false
		for _, event := range events {
			if event.Type == workflow.NetworkEventFinished && event.Request != nil &&
				strings.HasSuffix(event.Request.URL, "/api") && event.Response != nil &&
				string(event.Response.Body) == `{"ok":true}` {
				found = true
			}
		}
		mu.Unlock()
		if found {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	raw, _ := json.Marshal(events)
	t.Fatalf("did not observe finished /api event with body; events=%s", raw)
}

func TestInterceptRequests(t *testing.T) {
	server := newFeatureServer(t)
	_, _, page := newFeaturePage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stop, err := page.InterceptRequests(ctx, "*api*", func(_ context.Context, req workflow.NetworkRequest) (workflow.NetworkDecision, error) {
		if !strings.HasSuffix(req.URL, "/api") {
			return workflow.NetworkDecision{Action: workflow.NetworkContinue}, nil
		}
		return workflow.NetworkDecision{
			Action: workflow.NetworkFulfill,
			Response: &workflow.NetworkResponse{
				Status:  200,
				Headers: map[string]string{"Content-Type": "application/json"},
				Body:    []byte(`{"mock":true}`),
			},
		}, nil
	})
	if err != nil {
		t.Fatalf("InterceptRequests: %v", err)
	}
	defer stop()
	if err := page.Navigate(ctx, server.URL+"/net-page"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := page.WaitVisible(ctx, "#net-result", 5*time.Second); err != nil {
		t.Fatalf("WaitVisible: %v", err)
	}
	result, err := page.Eval(ctx, "document.getElementById('net-result').textContent")
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	if result != `{"mock":true}` {
		t.Fatalf("intercepted result = %v, want {\"mock\":true}", result)
	}
}

func TestBlockURLs(t *testing.T) {
	server := newFeatureServer(t)
	_, _, page := newFeaturePage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := page.Navigate(ctx, server.URL+"/form"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := page.BlockURLs(ctx, []string{"*blocked*"}); err != nil {
		t.Fatalf("BlockURLs: %v", err)
	}
	result, err := page.Eval(ctx, "fetch('/blocked').then(() => 'ok').catch(() => 'blocked')")
	if err != nil {
		t.Fatalf("Eval fetch: %v", err)
	}
	if result != "blocked" {
		t.Fatalf("blocked fetch result = %v, want blocked", result)
	}
}
