// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/beforeunload_test
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPageCloseHandlesBeforeUnload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<!doctype html><html><body>
<form>
  <input id="draft" />
  <button id="arm" type="button">arm</button>
</form>
<script>
document.getElementById('arm').addEventListener('click', function () {
  window.addEventListener('beforeunload', function (event) {
    event.preventDefault();
    event.returnValue = 'unsaved';
    return 'unsaved';
  });
});
</script>
</body></html>`)
	}))
	defer server.Close()

	manager := newSmokeManager(t, testChromePath(t))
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
	page, err := browserCtx.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if err := page.Navigate(ctx, server.URL); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := page.Fill(ctx, "#draft", "unsigned"); err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if err := page.Click(ctx, "#arm"); err != nil {
		t.Fatalf("Click arm: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- page.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("page.Close: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("page.Close did not return while beforeunload was armed")
	}
}
