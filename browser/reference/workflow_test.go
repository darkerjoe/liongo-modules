// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/reference/workflow_test
// +----------------------------------------------------------------------
package reference

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
)

type stubPage struct {
	workflow.Page
	url       string
	title     any
	navigate  error
	wait      error
	evalError error
	closed    bool
}

func (p *stubPage) Navigate(context.Context, string) error { return p.navigate }
func (p *stubPage) WaitVisible(context.Context, string, time.Duration) error {
	return p.wait
}
func (p *stubPage) Eval(context.Context, string, ...any) (any, error) {
	return p.title, p.evalError
}
func (p *stubPage) URL() string { return p.url }
func (p *stubPage) Close() error {
	p.closed = true
	return nil
}

type stubBrowser struct {
	page workflow.Page
	err  error
}

func (b stubBrowser) NewPage(context.Context) (workflow.Page, error) {
	return b.page, b.err
}

type stubEnv struct {
	browser workflow.Browser
}

func (stubEnv) Logger() *slog.Logger         { return slog.Default() }
func (stubEnv) Human() workflow.HumanHandler { return nil }
func (e stubEnv) Browser() workflow.Browser  { return e.browser }

func TestMetadata(t *testing.T) {
	w := New()
	if w.Name() != "reference.page-info" || w.Version() != "0.1.0" {
		t.Fatalf("unexpected workflow identity: %s %s", w.Name(), w.Version())
	}
	if w.Maturity() != workflow.MaturityExperimental {
		t.Fatalf("maturity = %s", w.Maturity())
	}
	if w.Description() == "" {
		t.Fatal("description is empty")
	}
	if w.Risk().Level != workflow.RiskMedium {
		t.Fatalf("risk = %v", w.Risk())
	}
	if !json.Valid(w.InputSchema()) {
		t.Fatal("invalid input schema")
	}
}

func TestRunValidationAndFailures(t *testing.T) {
	ctx := context.Background()
	w := New()
	cases := []struct {
		name string
		env  workflow.Environment
		raw  string
		want string
	}{
		{"invalid-json", stubEnv{}, `{`, "invalid input"},
		{"invalid-url", stubEnv{}, `{"url":"ftp://example.com"}`, "url must be an http or https URL"},
		{"no-browser", stubEnv{}, `{"url":"https://example.com"}`, "browser capability is unavailable"},
	}
	for _, tc := range cases {
		result, err := w.Run(ctx, tc.env, json.RawMessage(tc.raw))
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.name, err)
		}
		if result.Status != workflow.StatusFailed || result.Error != tc.want {
			t.Fatalf("%s: result = %+v, want %q", tc.name, result, tc.want)
		}
	}

	page := &stubPage{}
	navigateFailure := &stubPage{navigate: errors.New("navigate")}
	waitFailure := &stubPage{wait: errors.New("wait")}
	evalFailure := &stubPage{evalError: errors.New("eval")}

	runCases := []struct {
		name string
		env  workflow.Environment
		raw  string
		want string
	}{
		{"new-page", stubEnv{browser: stubBrowser{err: errors.New("new page")}}, `{"url":"https://example.com"}`, "open page failed"},
		{"navigate", stubEnv{browser: stubBrowser{page: navigateFailure}}, `{"url":"https://example.com"}`, "navigation failed"},
		{"wait", stubEnv{browser: stubBrowser{page: waitFailure}}, `{"url":"https://example.com","wait_selector":"#x","wait_timeout_ms":10}`, "waiting for selector failed"},
		{"eval", stubEnv{browser: stubBrowser{page: evalFailure}}, `{"url":"https://example.com"}`, "reading page title failed"},
	}
	for _, tc := range runCases {
		result, err := w.Run(ctx, tc.env, json.RawMessage(tc.raw))
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.name, err)
		}
		if result.Status != workflow.StatusFailed || result.Error != tc.want {
			t.Fatalf("%s: result = %+v, want %q", tc.name, result, tc.want)
		}
	}

	// A page is closed even when navigation fails.
	if !navigateFailure.closed {
		t.Fatal("failed page was not closed")
	}

	result, err := w.Run(ctx, stubEnv{browser: stubBrowser{page: page}}, json.RawMessage(`{"url":"https://example.com"}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != workflow.StatusFailed || result.Error != "reading page title failed" {
		// page has a nil title, but Eval returns nil,nil; encoding succeeds and
		// the reference workflow normalizes the title to an empty string.
		if result.Status != workflow.StatusSucceeded {
			t.Fatalf("result = %+v", result)
		}
	}
}

func TestRunSuccess(t *testing.T) {
	page := &stubPage{url: "https://example.com/", title: "Example"}
	result, err := New().Run(context.Background(), stubEnv{browser: stubBrowser{page: page}}, json.RawMessage(`{"url":"https://example.com/"}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != workflow.StatusSucceeded || !json.Valid(result.Output) {
		t.Fatalf("result = %+v", result)
	}
	var out struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal(result.Output, &out); err != nil {
		t.Fatalf("unmarshal output: %v", err)
	}
	if out.URL != page.url || out.Title != "Example" {
		t.Fatalf("output = %+v", out)
	}
	if !page.closed {
		t.Fatal("page was not closed")
	}
}
