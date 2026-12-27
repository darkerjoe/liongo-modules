// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/coverage_edges_test
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/darkerjoe/liongo-modules/browser/workflow"
)

func TestInputValidationErrors(t *testing.T) {
	ctx := context.Background()
	page := &Page{}
	if err := page.Type(ctx, "", "x"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Type empty selector: %v", err)
	}
	if err := page.Press(ctx, "#x", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Press empty key: %v", err)
	}
	if err := page.Press(ctx, "#x", "bad+"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Press bad combo: %v", err)
	}
	if err := page.DropFiles(ctx, "", nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("DropFiles empty selector: %v", err)
	}
	if err := page.DropFiles(ctx, "#x", nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("DropFiles empty files: %v", err)
	}
	if err := page.Upload(ctx, "#x", nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Upload empty files: %v", err)
	}
	dir := t.TempDir()
	if err := page.Upload(ctx, "#x", []string{dir}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Upload directory: %v", err)
	}
	if err := page.Navigate(ctx, ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Navigate empty url: %v", err)
	}
	if err := requireSelector(""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("requireSelector empty: %v", err)
	}

	region := &region{page: page}
	if err := region.Type(ctx, "", "x"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Region.Type empty selector: %v", err)
	}
	if err := region.Press(ctx, "", "Tab"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Region.Press empty selector: %v", err)
	}
	if err := region.Upload(ctx, "#x", nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Region.Upload empty files: %v", err)
	}
	if err := region.DropFiles(ctx, "#x", nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Region.DropFiles empty files: %v", err)
	}

	closed := &Page{}
	closed.closed.Store(true)
	if closed.URL() != "" {
		t.Fatal("closed page URL should be empty")
	}
	if err := (&Page{}).WaitVisible(ctx, "", time.Second); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("WaitVisible empty selector: %v", err)
	}
	if clock, cancel := operationContext(context.Background()); clock == nil || cancel == nil {
		t.Fatal("operationContext returned nil")
	}
}

func TestManagerAndContextEdgePaths(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	manager := &Manager{closeCh: make(chan struct{}), sem: make(chan struct{}, 1)}
	if _, err := manager.Acquire(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("Acquire cancelled = %v", err)
	}
	manager.closed.Store(true)
	if _, err := manager.Acquire(context.Background()); !errors.Is(err, ErrClosed) {
		t.Fatalf("Acquire closed = %v", err)
	}
	manager.Release(nil)

	empty := &Context{}
	if _, err := empty.NewPage(context.Background()); !errors.Is(err, ErrClosed) {
		t.Fatalf("empty Context.NewPage = %v", err)
	}
	if _, err := empty.NewPage(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Context.NewPage = %v", err)
	}
	empty.session = &browserSession{closed: true}
	if _, err := empty.NewPage(context.Background()); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed-session Context.NewPage = %v", err)
	}
}

func TestAccountAndCheckpointEdgePaths(t *testing.T) {
	if _, err := NewAccountManager(nil); err == nil {
		t.Fatal("NewAccountManager(nil) should fail")
	}
	accounts, err := NewAccountManager(&Manager{})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	if err := accounts.Register(Account{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty account = %v", err)
	}
	if err := accounts.Register(Account{ID: "a", Profile: "p"}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := accounts.Register(Account{ID: "a", Profile: "p2"}); !errors.Is(err, ErrAccountExists) {
		t.Fatalf("duplicate ID = %v", err)
	}
	if err := accounts.Register(Account{ID: "b", Profile: "p"}); !errors.Is(err, ErrAccountExists) {
		t.Fatalf("duplicate profile = %v", err)
	}
	if _, err := accounts.Acquire(context.Background(), "missing"); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("missing account = %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := accounts.Acquire(cancelled, "a"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled account = %v", err)
	}
	if err := accounts.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := accounts.Acquire(context.Background(), "a"); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed account = %v", err)
	}

	store := NewMemoryCheckpointStore()
	if _, _, err := store.Load(cancelled, "k"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Load cancelled = %v", err)
	}
	if err := store.Save(cancelled, "k", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("Save cancelled = %v", err)
	}
	if err := store.Save(context.Background(), "", nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Save empty key = %v", err)
	}
	if err := store.Delete(cancelled, "k"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Delete cancelled = %v", err)
	}
	if err := store.Delete(context.Background(), ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Delete empty key = %v", err)
	}
	if got := contextErr(nil); got != nil {
		t.Fatalf("contextErr(nil) = %v", got)
	}
	var nilCheckpoint *checkpointState
	if nilCheckpoint.checkpointKey() != "" || nilCheckpoint.checkpoint() != nil {
		t.Fatal("nil checkpoint should be empty")
	}
	if err := nilCheckpoint.delete(context.Background()); !errors.Is(err, workflow.ErrCheckpointUnavailable) {
		t.Fatalf("nil checkpoint delete = %v", err)
	}
}

func TestMiscellaneousAdapters(t *testing.T) {
	rodDiscardLogger{}.Println("ignored")
	file, err := os.CreateTemp("", "liongo-upload-*.txt")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	name := file.Name()
	if err := file.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	defer os.Remove(name)
	if err := os.WriteFile(filepath.Clean(name), []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if abs, err := validateFiles([]string{name}); err != nil || len(abs) != 1 {
		t.Fatalf("validateFiles = %v, %v", abs, err)
	}
}
