// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/runtime_edges_test
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"errors"
	"testing"

	"github.com/go-rod/rod/lib/input"
)

func TestParseKeyCombo(t *testing.T) {
	mods, key, err := parseKeyCombo("ctrl+shift+enter")
	if err != nil || len(mods) != 2 || key != input.Enter {
		t.Fatalf("ctrl+shift+enter: mods=%v key=%v err=%v", mods, key, err)
	}
	mods, key, err = parseKeyCombo("a")
	if err != nil || len(mods) != 0 || key != input.Key('a') {
		t.Fatalf("a: mods=%v key=%v err=%v", mods, key, err)
	}
	mods, key, err = parseKeyCombo("A")
	if err != nil || len(mods) != 1 || mods[0] != input.ShiftLeft || key != input.Key('a') {
		t.Fatalf("A: mods=%v key=%v err=%v", mods, key, err)
	}
	mods, key, err = parseKeyCombo("alt+option+meta+cmd+command+win+windows+tab")
	if err != nil || len(mods) != 7 || key != input.Tab {
		t.Fatalf("modifier aliases: mods=%v key=%v err=%v", mods, key, err)
	}
	for _, spec := range []string{"", "bad+a", "ab", "é", "ctrl+"} {
		if _, _, err := parseKeyCombo(spec); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("spec %q: err=%v, want ErrInvalidInput", spec, err)
		}
	}
}

func TestManagerClosedAndSessionSweep(t *testing.T) {
	manager := &Manager{
		sessions:    make(map[string]*browserSession),
		allSessions: make(map[*browserSession]struct{}),
		closeCh:     make(chan struct{}),
	}
	session := &browserSession{profileName: "sweep-profile"}
	manager.sessions[session.profileName] = session
	manager.allSessions[session] = struct{}{}
	manager.checkSessions()
	if _, ok := manager.sessions[session.profileName]; ok {
		t.Fatal("unhealthy session was not removed from sessions")
	}
	if _, ok := manager.allSessions[session]; ok {
		t.Fatal("unhealthy session was not removed from allSessions")
	}

	manager.closed.Store(true)
	if _, err := manager.Acquire(context.Background()); !errors.Is(err, ErrClosed) {
		t.Fatalf("Acquire after close = %v", err)
	}
}

func TestRunnerCheckpointAndPageOperationError(t *testing.T) {
	store := NewMemoryCheckpointStore()
	env := &runEnvironment{checkpoint: newCheckpointState(store, "k", nil)}
	if err := env.DeleteCheckpoint(context.Background()); err != nil {
		t.Fatalf("DeleteCheckpoint: %v", err)
	}

	page := &Page{}
	if err := page.operationError(context.Background(), nil); err != nil {
		t.Fatalf("operationError(nil) = %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	expected := cancelled.Err()
	if err := page.operationError(cancelled, errors.New("underlying")); !errors.Is(err, expected) {
		t.Fatalf("operationError(cancelled) = %v, want %v", err, expected)
	}
}


