// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/checkpoint_test
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
)

func TestRunnerCheckpointResume(t *testing.T) {
	manager, err := NewManager(ManagerOptions{
		ExecutablePath: testExecutable(t),
		UserDataRoot:   t.TempDir(),
		MaxWorkers:     1,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer manager.Close()

	var calls int
	wf := stubWorkflow{
		name: "test.checkpoint",
		run: func(ctx context.Context, env workflow.Environment, _ json.RawMessage) (workflow.Result, error) {
			calls++
			cp, ok := env.(workflow.CheckpointEnvironment)
			if !ok {
				return workflow.Result{Status: workflow.StatusFailed, Error: "checkpoint environment unavailable"}, nil
			}
			if cp.CheckpointKey() != "job-1" {
				return workflow.Result{Status: workflow.StatusFailed, Error: "unexpected checkpoint key"}, nil
			}
			if len(cp.Checkpoint()) == 0 {
				if err := cp.SaveCheckpoint(ctx, json.RawMessage(`{"step":1}`)); err != nil {
					return workflow.Result{Status: workflow.StatusFailed, Error: err.Error()}, nil
				}
				return workflow.Result{
					Status: workflow.StatusNeedsHuman,
					Human:  &workflow.HumanRequest{Kind: workflow.HumanConfirmation, Prompt: "confirm"},
				}, nil
			}
			return workflow.Result{Status: workflow.StatusSucceeded, Output: cp.Checkpoint()}, nil
		},
	}
	registry := workflow.NewRegistry()
	if err := registry.Register(wf); err != nil {
		t.Fatalf("Register: %v", err)
	}
	store := NewMemoryCheckpointStore()
	runner, err := NewRunner(RunnerOptions{
		Manager:     manager,
		Registry:    registry,
		Checkpoints: store,
	})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	defer runner.Close()

	ctx := context.Background()
	first, err := runner.Run(ctx, wf.name, json.RawMessage(`{}`), RunOptions{CheckpointKey: "job-1"})
	if err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if first.Status != workflow.StatusNeedsHuman {
		t.Fatalf("first status = %q, want needs_human", first.Status)
	}
	state, ok, err := store.Load(ctx, "job-1")
	if err != nil || !ok || string(state) != `{"step":1}` {
		t.Fatalf("checkpoint after first Run = %s, ok=%v, err=%v", state, ok, err)
	}

	second, err := runner.Run(ctx, wf.name, json.RawMessage(`{}`), RunOptions{CheckpointKey: "job-1"})
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if second.Status != workflow.StatusSucceeded || string(second.Output) != `{"step":1}` {
		t.Fatalf("second result = %+v", second)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	if _, ok, err := store.Load(ctx, "job-1"); err != nil || ok {
		t.Fatalf("checkpoint was not deleted after success: ok=%v err=%v", ok, err)
	}
}

func TestRunnerCheckpointKeyRequiresStore(t *testing.T) {
	runner, manager := newTestRunner(t, stubWorkflow{name: "test.no-store"})
	defer manager.Close()
	_, err := runner.Run(
		context.Background(),
		"test.no-store",
		json.RawMessage(`{}`),
		RunOptions{CheckpointKey: "job-1"},
	)
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error = %v, want ErrInvalidInput", err)
	}
}
