// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/runner_test
// +----------------------------------------------------------------------
package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/darkerjoe/liongo-modules/browser/reference"
	"github.com/darkerjoe/liongo-modules/browser/workflow"
)

type stubWorkflow struct {
	name   string
	schema json.RawMessage
	run    func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error)
}

func (w stubWorkflow) Name() string {
	if w.name != "" {
		return w.name
	}
	return "test.workflow"
}
func (w stubWorkflow) Version() string             { return "0.1.0" }
func (w stubWorkflow) Description() string         { return "stub workflow" }
func (w stubWorkflow) Maturity() workflow.Maturity { return workflow.MaturityExperimental }
func (w stubWorkflow) Risk() workflow.Risk {
	return workflow.Risk{
		Level:        workflow.RiskLow,
		Capabilities: []string{"test"},
		Description:  "test workflow",
	}
}
func (w stubWorkflow) InputSchema() json.RawMessage {
	if len(w.schema) == 0 {
		return json.RawMessage(`{"type":"object"}`)
	}
	return w.schema
}
func (w stubWorkflow) Run(ctx context.Context, env workflow.Environment, input json.RawMessage) (workflow.Result, error) {
	if w.run == nil {
		return workflow.Result{Status: workflow.StatusSucceeded}, nil
	}
	return w.run(ctx, env, input)
}

func newTestRunner(t *testing.T, workflows ...workflow.Workflow) (*Runner, *Manager) {
	t.Helper()
	manager, err := NewManager(ManagerOptions{
		ExecutablePath: testExecutable(t),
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

	registry := workflow.NewRegistry()
	for _, w := range workflows {
		if err := registry.Register(w); err != nil {
			t.Fatalf("Register(%q): %v", w.Name(), err)
		}
	}
	runner, err := NewRunner(RunnerOptions{Manager: manager, Registry: registry})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	return runner, manager
}

func TestNewRunnerRequiresDependencies(t *testing.T) {
	if _, err := NewRunner(RunnerOptions{}); err == nil {
		t.Fatal("NewRunner accepted nil Manager and Registry")
	}
	manager, err := NewManager(ManagerOptions{ExecutablePath: testExecutable(t), UserDataRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer manager.Close()
	if _, err := NewRunner(RunnerOptions{Manager: manager}); err == nil {
		t.Fatal("NewRunner accepted nil Registry")
	}
}

func TestRunnerRejectsInvalidProfile(t *testing.T) {
	runner, _ := newTestRunner(t, stubWorkflow{name: "test.profile"})
	_, err := runner.Run(context.Background(), "test.profile", json.RawMessage(`{}`), RunOptions{Profile: "../escape"})
	if !errors.Is(err, ErrInvalidProfile) {
		t.Fatalf("error = %v, want ErrInvalidProfile", err)
	}
}

func TestRunnerValidatesInput(t *testing.T) {
	executed := false
	wf := stubWorkflow{
		name:   "test.echo",
		schema: json.RawMessage(`{"type":"object","required":["name"],"properties":{"name":{"type":"string"}}}`),
		run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
			executed = true
			return workflow.Result{Status: workflow.StatusSucceeded}, nil
		},
	}
	runner, _ := newTestRunner(t, wf)

	ctx := context.Background()
	if _, err := runner.Run(ctx, "missing.workflow", json.RawMessage(`{}`), RunOptions{}); err == nil {
		t.Fatal("Run with unknown workflow succeeded")
	}
	if _, err := runner.Run(ctx, wf.name, json.RawMessage(`{}`), RunOptions{}); err == nil {
		t.Fatal("Run accepted input that violates InputSchema")
	}
	if _, err := runner.Run(ctx, wf.name, json.RawMessage(`{`), RunOptions{}); err == nil {
		t.Fatal("Run accepted invalid JSON input")
	}
	if executed {
		t.Fatal("workflow ran despite input validation failure")
	}

	result, err := runner.Run(ctx, wf.name, json.RawMessage(`{"name":"liongo"}`), RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Status != workflow.StatusSucceeded || !executed {
		t.Fatalf("result = %+v, executed = %v", result, executed)
	}
}

func TestRunnerRejectsInvalidInputSchema(t *testing.T) {
	wf := stubWorkflow{
		name:   "test.bad-schema",
		schema: json.RawMessage(`{"type":123}`),
	}
	runner, _ := newTestRunner(t, wf)
	if _, err := runner.Run(context.Background(), wf.name, json.RawMessage(`{}`), RunOptions{}); err == nil {
		t.Fatal("Run accepted a workflow with an invalid InputSchema")
	}
}

func TestRunnerResultSemantics(t *testing.T) {
	tests := []struct {
		name       string
		run        func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error)
		wantStatus workflow.Status
		wantErr    bool
		wantError  string
	}{
		{
			name: "succeeded",
			run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
				return workflow.Result{Status: workflow.StatusSucceeded, Output: json.RawMessage(`{"ok":true}`)}, nil
			},
			wantStatus: workflow.StatusSucceeded,
		},
		{
			name: "empty status",
			run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
				return workflow.Result{}, nil
			},
			wantErr: true,
		},
		{
			name: "unknown status",
			run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
				return workflow.Result{Status: "mystery"}, nil
			},
			wantErr: true,
		},
		{
			name: "failed without error",
			run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
				return workflow.Result{Status: workflow.StatusFailed}, nil
			},
			wantErr: true,
		},
		{
			name: "needs human without request",
			run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
				return workflow.Result{Status: workflow.StatusNeedsHuman}, nil
			},
			wantErr: true,
		},
		{
			name: "invalid output",
			run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
				return workflow.Result{Status: workflow.StatusSucceeded, Output: json.RawMessage(`{`)}, nil
			},
			wantErr: true,
		},
		{
			name: "failed",
			run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
				return workflow.Result{Status: workflow.StatusFailed, Error: "boom"}, nil
			},
			wantStatus: workflow.StatusFailed,
			wantError:  "boom",
		},
		{
			name: "retryable",
			run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
				return workflow.Result{Status: workflow.StatusRetryable, Error: "later", RetryAfter: time.Second}, nil
			},
			wantStatus: workflow.StatusRetryable,
			wantError:  "later",
		},
		{
			name: "needs human",
			run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
				return workflow.Result{
					Status: workflow.StatusNeedsHuman,
					Human:  &workflow.HumanRequest{Kind: workflow.HumanConfirmation, Prompt: "confirm"},
				}, nil
			},
			wantStatus: workflow.StatusNeedsHuman,
		},
		{
			name: "cancelled",
			run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
				return workflow.Result{Status: workflow.StatusCancelled}, nil
			},
			wantStatus: workflow.StatusCancelled,
		},
		{
			name: "workflow error",
			run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
				return workflow.Result{}, errors.New("workflow failed")
			},
			wantStatus: workflow.StatusFailed,
			wantError:  "workflow failed",
		},
	}

	registry := workflow.NewRegistry()
	for _, tc := range tests {
		wf := stubWorkflow{name: testWorkflowName(tc.name), run: tc.run}
		if err := registry.Register(wf); err != nil {
			t.Fatalf("Register(%q): %v", wf.name, err)
		}
	}
	manager, err := NewManager(ManagerOptions{ExecutablePath: testExecutable(t), UserDataRoot: t.TempDir(), MaxWorkers: 1})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer manager.Close()
	runner, err := NewRunner(RunnerOptions{Manager: manager, Registry: registry})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := runner.Run(context.Background(), testWorkflowName(tc.name), json.RawMessage(`{}`), RunOptions{})
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Run succeeded, want contract error; result = %+v", result)
				}
				return
			}
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if result.Status != tc.wantStatus {
				t.Fatalf("status = %q, want %q", result.Status, tc.wantStatus)
			}
			if tc.wantError != "" && !strings.Contains(result.Error, tc.wantError) {
				t.Fatalf("result.Error = %q, want containing %q", result.Error, tc.wantError)
			}
		})
	}
}

func TestRunnerContextCancellation(t *testing.T) {
	started := make(chan struct{})
	wf := stubWorkflow{
		name: "test.blocking",
		run: func(ctx context.Context, _ workflow.Environment, _ json.RawMessage) (workflow.Result, error) {
			close(started)
			<-ctx.Done()
			return workflow.Result{Status: workflow.StatusSucceeded}, nil
		},
	}
	runner, _ := newTestRunner(t, wf)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	result, err := runner.Run(ctx, wf.name, json.RawMessage(`{}`), RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Status != workflow.StatusCancelled {
		t.Fatalf("status = %q, want cancelled", result.Status)
	}

	cancelledCtx, cancel2 := context.WithCancel(context.Background())
	cancel2()
	result, err = runner.Run(cancelledCtx, wf.name, json.RawMessage(`{}`), RunOptions{})
	if err != nil {
		t.Fatalf("Run with cancelled context: %v", err)
	}
	if result.Status != workflow.StatusCancelled {
		t.Fatalf("cancelled context status = %q, want cancelled", result.Status)
	}
}

func TestRunnerHumanHandler(t *testing.T) {
	wf := stubWorkflow{
		name: "test.human",
		run: func(ctx context.Context, env workflow.Environment, _ json.RawMessage) (workflow.Result, error) {
			response, err := env.Human().Request(ctx, workflow.HumanRequest{
				Kind:   workflow.HumanConfirmation,
				Prompt: "continue?",
			})
			if err != nil {
				return workflow.Result{Status: workflow.StatusFailed, Error: err.Error()}, nil
			}
			return workflow.Result{
				Status: workflow.StatusSucceeded,
				Output: json.RawMessage(`{"confirmed":` + boolJSON(response.Confirmed) + `}`),
			}, nil
		},
	}
	runner, _ := newTestRunner(t, wf)
	ctx := context.Background()

	result, err := runner.Run(ctx, wf.name, json.RawMessage(`{}`), RunOptions{})
	if err != nil {
		t.Fatalf("Run without human handler: %v", err)
	}
	if result.Status != workflow.StatusFailed || !strings.Contains(result.Error, workflow.ErrHumanUnavailable.Error()) {
		t.Fatalf("without human handler result = %+v, want failed with ErrHumanUnavailable", result)
	}

	defaultHuman := humanFunc(func(context.Context, workflow.HumanRequest) (workflow.HumanResponse, error) {
		return workflow.HumanResponse{Confirmed: true}, nil
	})
	runner, err = NewRunner(RunnerOptions{
		Manager:  runner.manager,
		Registry: runner.registry,
		Human:    defaultHuman,
	})
	if err != nil {
		t.Fatalf("NewRunner with human: %v", err)
	}
	result, err = runner.Run(ctx, wf.name, json.RawMessage(`{}`), RunOptions{})
	if err != nil {
		t.Fatalf("Run with default human handler: %v", err)
	}
	if result.Status != workflow.StatusSucceeded {
		t.Fatalf("with default human handler result = %+v", result)
	}

	overrideHuman := humanFunc(func(context.Context, workflow.HumanRequest) (workflow.HumanResponse, error) {
		return workflow.HumanResponse{Confirmed: false}, nil
	})
	result, err = runner.Run(ctx, wf.name, json.RawMessage(`{}`), RunOptions{Human: overrideHuman})
	if err != nil {
		t.Fatalf("Run with override human handler: %v", err)
	}
	if result.Status != workflow.StatusSucceeded || string(result.Output) != `{"confirmed":false}` {
		t.Fatalf("with override human handler result = %+v, want confirmed=false", result)
	}
}

func TestRunnerDoesNotStartBrowserForNonBrowserWorkflow(t *testing.T) {
	wf := stubWorkflow{
		name: "test.non-browser",
		run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
			return workflow.Result{Status: workflow.StatusSucceeded}, nil
		},
	}
	runner, _ := newTestRunner(t, wf)
	result, err := runner.Run(context.Background(), wf.name, json.RawMessage(`{}`), RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Status != workflow.StatusSucceeded {
		t.Fatalf("status = %q, want succeeded", result.Status)
	}
}

func TestRunnerLogsDoNotContainInputOrOutput(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	manager, err := NewManager(ManagerOptions{
		ExecutablePath: testExecutable(t),
		UserDataRoot:   t.TempDir(),
		Headless:       true,
		MaxWorkers:     1,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer manager.Close()

	registry := workflow.NewRegistry()
	wf := stubWorkflow{
		name:   "test.logging",
		schema: json.RawMessage(`{"type":"object","required":["secret"]}`),
		run: func(context.Context, workflow.Environment, json.RawMessage) (workflow.Result, error) {
			return workflow.Result{
				Status: workflow.StatusSucceeded,
				Output: json.RawMessage(`{"token":"OUTPUT_SECRET_456"}`),
			}, nil
		},
	}
	if err := registry.Register(wf); err != nil {
		t.Fatalf("Register: %v", err)
	}
	runner, err := NewRunner(RunnerOptions{Manager: manager, Registry: registry, Logger: logger})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	if _, err := runner.Run(context.Background(), wf.name, json.RawMessage(`{"secret":"INPUT_SECRET_123"}`), RunOptions{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	output := logs.String()
	if strings.Contains(output, "INPUT_SECRET_123") || strings.Contains(output, "OUTPUT_SECRET_456") {
		t.Fatalf("runner log contains input or output secret: %s", output)
	}
	if !strings.Contains(output, "workflow run started") {
		t.Fatalf("expected runner lifecycle logs, got: %s", output)
	}
}

func TestReferenceWorkflowRejectsNonHTTPURL(t *testing.T) {
	runner, _ := newTestRunner(t, reference.New())
	result, err := runner.Run(
		context.Background(),
		reference.New().Name(),
		json.RawMessage(`{"url":"file:///etc/passwd"}`),
		RunOptions{},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Status != workflow.StatusFailed || !strings.Contains(result.Error, "http or https") {
		t.Fatalf("result = %+v, want failed with http/https error", result)
	}
}

func TestRunnerReusesPersistentContext(t *testing.T) {
	chrome := testChromePath(t)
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

	server := newSmokeServer(t)
	wf := stubWorkflow{
		name: "test.persistent",
		run: func(ctx context.Context, env workflow.Environment, _ json.RawMessage) (workflow.Result, error) {
			page, err := env.Browser().NewPage(ctx)
			if err != nil {
				return workflow.Result{Status: workflow.StatusFailed, Error: err.Error()}, nil
			}
			if err := page.Navigate(ctx, server.URL+"/"); err != nil {
				return workflow.Result{Status: workflow.StatusFailed, Error: err.Error()}, nil
			}
			return workflow.Result{Status: workflow.StatusSucceeded}, nil
		},
	}
	registry := workflow.NewRegistry()
	if err := registry.Register(wf); err != nil {
		t.Fatalf("Register: %v", err)
	}
	runner, err := NewRunner(RunnerOptions{Manager: manager, Registry: registry})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	t.Cleanup(func() {
		if err := runner.Close(); err != nil {
			t.Errorf("Runner.Close: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var first *browserSession
	for i := 0; i < 2; i++ {
		result, err := runner.Run(ctx, wf.name, json.RawMessage(`{}`), RunOptions{Profile: "persistent"})
		if err != nil {
			t.Fatalf("Run %d: %v", i+1, err)
		}
		if result.Status != workflow.StatusSucceeded {
			t.Fatalf("Run %d status = %q, error = %q", i+1, result.Status, result.Error)
		}
		manager.sessionsMu.Lock()
		current := manager.sessions["persistent"]
		manager.sessionsMu.Unlock()
		if current == nil {
			t.Fatal("persistent browser session was not retained by the Manager")
		}
		if i == 0 {
			first = current
		} else if current != first {
			t.Fatal("second Run did not reuse the persistent browser session")
		}
	}
}

func TestRunnerConcurrentPersistentRuns(t *testing.T) {
	chrome := testChromePath(t)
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

	server := newSmokeServer(t)
	wf := stubWorkflow{
		name: "test.concurrent",
		run: func(ctx context.Context, env workflow.Environment, _ json.RawMessage) (workflow.Result, error) {
			page, err := env.Browser().NewPage(ctx)
			if err != nil {
				return workflow.Result{Status: workflow.StatusFailed, Error: err.Error()}, nil
			}
			if err := page.Navigate(ctx, server.URL+"/"); err != nil {
				return workflow.Result{Status: workflow.StatusFailed, Error: err.Error()}, nil
			}
			return workflow.Result{Status: workflow.StatusSucceeded}, nil
		},
	}
	registry := workflow.NewRegistry()
	if err := registry.Register(wf); err != nil {
		t.Fatalf("Register: %v", err)
	}
	runner, err := NewRunner(RunnerOptions{Manager: manager, Registry: registry})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	t.Cleanup(func() {
		if err := runner.Close(); err != nil {
			t.Errorf("Runner.Close: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const runs = 4
	errs := make(chan error, runs)
	var wg sync.WaitGroup
	for i := 0; i < runs; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := runner.Run(ctx, wf.name, json.RawMessage(`{}`), RunOptions{Profile: "concurrent"})
			if err != nil {
				errs <- err
				return
			}
			if result.Status != workflow.StatusSucceeded {
				errs <- errors.New(result.Error)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Run: %v", err)
	}

	manager.sessionsMu.Lock()
	sessions := len(manager.sessions)
	manager.sessionsMu.Unlock()
	if sessions != 1 {
		t.Fatalf("pooled sessions = %d, want 1", sessions)
	}
}

func TestRunnerReferenceWorkflow(t *testing.T) {
	chrome := testChromePath(t)
	manager, err := NewManager(ManagerOptions{
		ExecutablePath: chrome,
		UserDataRoot:   t.TempDir(),
		Headless:       true,
		MaxWorkers:     1,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer manager.Close()

	registry := workflow.NewRegistry()
	if err := registry.Register(reference.New()); err != nil {
		t.Fatalf("Register reference workflow: %v", err)
	}
	runner, err := NewRunner(RunnerOptions{Manager: manager, Registry: registry})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	server := newSmokeServer(t)
	targetURL := server.URL + "/"
	input, err := json.Marshal(map[string]any{
		"url":             targetURL,
		"wait_selector":   "#title",
		"wait_timeout_ms": 5000,
	})
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	result, err := runner.Run(ctx, reference.New().Name(), input, RunOptions{})
	if err != nil {
		t.Fatalf("Run reference workflow: %v", err)
	}
	if result.Status != workflow.StatusSucceeded {
		t.Fatalf("reference workflow status = %q, error = %q", result.Status, result.Error)
	}
	var output struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal(result.Output, &output); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if output.URL != targetURL || output.Title != "Liongo Browser" {
		t.Fatalf("output = %+v, want url=%q title=Liongo Browser", output, targetURL)
	}
}

type humanFunc func(context.Context, workflow.HumanRequest) (workflow.HumanResponse, error)

func (f humanFunc) Request(ctx context.Context, req workflow.HumanRequest) (workflow.HumanResponse, error) {
	return f(ctx, req)
}

func testExecutable(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return path
}

func testWorkflowName(name string) string {
	return "case." + strings.ReplaceAll(name, " ", "-")
}

func boolJSON(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
