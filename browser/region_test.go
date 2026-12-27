// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/region_test
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
)

func TestRegionOperations(t *testing.T) {
	chrome := testChromePath(t)
	manager := newSmokeManager(t, chrome)
	defer manager.Close()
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
	page, err := browserCtx.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if err := page.Navigate(ctx, server.URL+"/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	region := &region{page: page}

	if err := region.WaitVisible(ctx, "#title", 5*time.Second); err != nil {
		t.Fatalf("WaitVisible: %v", err)
	}
	if err := region.Type(ctx, "#name", "typed"); err != nil {
		t.Fatalf("Type: %v", err)
	}
	if err := region.Press(ctx, "#name", "Tab"); err != nil {
		t.Fatalf("Press: %v", err)
	}
	if err := region.Fill(ctx, "#name", "filled"); err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if err := region.Click(ctx, "#go"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	value, err := region.Eval(ctx, "document.getElementById('result').textContent")
	if err != nil || value != "filled" {
		t.Fatalf("Eval result = %v, err = %v", value, err)
	}
	html, err := region.HTML(ctx)
	if err != nil || html == "" {
		t.Fatalf("HTML = %q, err = %v", html, err)
	}
	png, err := region.Screenshot(ctx)
	if err != nil || len(png) == 0 {
		t.Fatalf("Screenshot len=%d err=%v", len(png), err)
	}
	upload := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(upload, []byte("upload"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := region.Upload(ctx, "#file", []string{upload}); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if err := region.DropFiles(ctx, "#title", []string{upload}); err != nil {
		t.Fatalf("DropFiles: %v", err)
	}
	if _, err := page.Frame(ctx, ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Frame empty selector: %v", err)
	}
	if _, err := page.Frame(ctx, "#missing-frame"); err == nil {
		t.Fatal("Frame missing element should fail")
	}
	if _, err := page.Shadow(ctx, ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Shadow empty selector: %v", err)
	}
	if _, err := page.Shadow(ctx, "#missing-shadow"); err == nil {
		t.Fatal("Shadow missing element should fail")
	}
}

func TestFrameAndShadowRegionRootBranches(t *testing.T) {
	server := newFeatureServer(t)
	for _, tc := range []struct {
		name     string
		path     string
		selector string
		input    string
		button   string
		output   string
	}{
		{"frame", "/frame", "#fr", "#fi", "#fb", "#fo"},
		{"shadow", "/shadow", "#host", "#si", "#sb", "#so"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, page := newFeaturePage(t)
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			if err := page.Navigate(ctx, server.URL+tc.path); err != nil {
				t.Fatalf("Navigate: %v", err)
			}
			var (
				region workflow.Region
				err    error
			)
			if tc.name == "frame" {
				region, err = page.Frame(ctx, tc.selector)
			} else {
				region, err = page.Shadow(ctx, tc.selector)
			}
			if err != nil {
				t.Fatalf("region: %v", err)
			}
			if err := region.Type(ctx, tc.input, "region"); err != nil {
				t.Fatalf("Type: %v", err)
			}
			if err := region.Click(ctx, tc.button); err != nil {
				t.Fatalf("Click: %v", err)
			}
			expression := "document.querySelector('" + tc.output + "').textContent"
			if tc.name == "shadow" {
				expression = "this.querySelector('" + tc.output + "').textContent"
			}
			value, err := region.Eval(ctx, expression)
			if err != nil || value != "region" {
				t.Fatalf("Eval = %v, err = %v", value, err)
			}
			if _, err := region.HTML(ctx); err != nil {
				t.Fatalf("HTML: %v", err)
			}
			if tc.name == "frame" {
				if _, err := region.Screenshot(ctx); err != nil {
					t.Fatalf("Screenshot: %v", err)
				}
			}
		})
	}
}

func TestPageEvalError(t *testing.T) {
	_, _, page := newFeaturePage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := page.Eval(ctx, "throw new Error('eval failure')"); err == nil {
		t.Fatal("Eval should return a JavaScript error")
	}
}

func TestManagerValidationErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-browser")
	if _, err := NewManager(ManagerOptions{ExecutablePath: missing}); err == nil {
		t.Fatal("NewManager accepted a missing executable")
	}
	if _, err := NewManager(ManagerOptions{ExecutablePath: t.TempDir()}); err == nil {
		t.Fatal("NewManager accepted a directory as executable")
	}
	manager, err := NewManager(ManagerOptions{UserDataRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer manager.Close()
	if _, err := manager.startSession(context.Background(), "../bad"); !errors.Is(err, ErrInvalidProfile) {
		t.Fatalf("startSession invalid profile = %v", err)
	}
}

func TestValidProfileName(t *testing.T) {
	for _, name := range []string{"", ".hidden", "trailing.", "bad name", "bad/name", "ok-profile_1"} {
		got := validProfileName(name)
		want := name == "ok-profile_1"
		if got != want {
			t.Fatalf("validProfileName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestInterceptRequestsContinue(t *testing.T) {
	chrome := testChromePath(t)
	manager := newSmokeManager(t, chrome)
	defer manager.Close()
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
	page, err := browserCtx.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if _, err := page.InterceptRequests(ctx, "*", nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nil interceptor: %v", err)
	}
	var calls atomic.Int32
	stop, err := page.InterceptRequests(ctx, "*", func(_ context.Context, _ workflow.NetworkRequest) (workflow.NetworkDecision, error) {
		calls.Add(1)
		return workflow.NetworkDecision{
			Action:  workflow.NetworkContinue,
			Request: &workflow.NetworkRequest{Headers: map[string]string{"X-Liongo-Test": "1"}},
		}, nil
	})
	if err != nil {
		t.Fatalf("InterceptRequests: %v", err)
	}
	if err := page.Navigate(ctx, server.URL+"/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if calls.Load() == 0 {
		t.Fatal("interceptor was not called")
	}
	stop()
}

func TestInterceptRequestsFailurePaths(t *testing.T) {
	for _, mode := range []string{"abort", "interceptor-error", "fulfill-missing-response"} {
		t.Run(mode, func(t *testing.T) {
			server := newFeatureServer(t)
			_, _, page := newFeaturePage(t)
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			var calls atomic.Int32
			stop, err := page.InterceptRequests(ctx, "*api*", func(_ context.Context, _ workflow.NetworkRequest) (workflow.NetworkDecision, error) {
				calls.Add(1)
				switch mode {
				case "abort":
					return workflow.NetworkDecision{Action: workflow.NetworkAbort}, nil
				case "interceptor-error":
					return workflow.NetworkDecision{}, errors.New("interceptor failure")
				default:
					return workflow.NetworkDecision{Action: workflow.NetworkFulfill}, nil
				}
			})
			if err != nil {
				t.Fatalf("InterceptRequests: %v", err)
			}
			defer stop()
			if err := page.Navigate(ctx, server.URL+"/net-page"); err != nil {
				t.Fatalf("Navigate: %v", err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for calls.Load() == 0 && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			if calls.Load() == 0 {
				t.Fatal("interceptor was not called")
			}
		})
	}
}

func TestContextAndSupportingHelpers(t *testing.T) {
	ctx := context.Background()
	c := &Context{}
	if !c.isClosed() || c.String() != "browser.Context(ephemeral)" {
		t.Fatalf("unexpected empty context state: closed=%v string=%q", c.isClosed(), c.String())
	}
	c.session = &browserSession{profileName: "support-profile"}
	if c.String() != `browser.Context(profile="support-profile")` {
		t.Fatalf("profile string = %q", c.String())
	}

	p := &Page{}
	p.markClosed()
	if err := p.operationError(ctx, errors.New("ignored")); !errors.Is(err, ErrClosed) {
		t.Fatalf("operationError = %v", err)
	}

	accounts, err := NewAccountManager(&Manager{})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	if err := accounts.Close(); err != nil {
		t.Fatalf("AccountManager.Close: %v", err)
	}
	if err := accounts.Register(Account{ID: "a", Profile: "p"}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Register after close = %v", err)
	}
	if _, err := (&AccountSession{}).NewPage(ctx); !errors.Is(err, ErrClosed) {
		t.Fatalf("nil AccountSession.NewPage = %v", err)
	}

	store := NewMemoryCheckpointStore()
	checkpoint := newCheckpointState(store, "support-key", nil)
	if err := checkpoint.save(ctx, []byte(`{"ok":true}`)); err != nil {
		t.Fatalf("checkpoint save: %v", err)
	}
	if got := checkpoint.checkpoint(); string(got) != `{"ok":true}` {
		t.Fatalf("checkpoint = %s", got)
	}
	if err := checkpoint.delete(ctx); err != nil {
		t.Fatalf("checkpoint delete: %v", err)
	}
	if got := checkpoint.checkpoint(); got != nil {
		t.Fatalf("checkpoint after delete = %s", got)
	}

	env := &runEnvironment{logger: nil, checkpoint: checkpoint}
	if env.Logger() != nil {
		t.Fatal("Logger should preserve nil")
	}
	if env.CheckpointKey() != "support-key" {
		t.Fatalf("checkpoint key = %q", env.CheckpointKey())
	}
}
