// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/accounts_test
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAccountManagerSerializesAccountAccess(t *testing.T) {
	chrome := testChromePath(t)
	manager := newSmokeManager(t, chrome)
	accounts, err := NewAccountManager(manager)
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	if err := accounts.Register(Account{ID: "account-a", Profile: "profile-a"}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := accounts.Register(Account{ID: "account-a", Profile: "other"}); !errors.Is(err, ErrAccountExists) {
		t.Fatalf("duplicate account error = %v, want ErrAccountExists", err)
	}
	if err := accounts.Register(Account{ID: "account-b", Profile: "profile-a"}); !errors.Is(err, ErrAccountExists) {
		t.Fatalf("duplicate profile error = %v, want ErrAccountExists", err)
	}
	listed := accounts.List()
	if len(listed) != 1 || listed[0].ID != "account-a" {
		t.Fatalf("List = %v", listed)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	session, err := accounts.Acquire(ctx, "account-a")
	if err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	if session.Account().Profile != "profile-a" {
		t.Fatalf("profile = %q, want profile-a", session.Account().Profile)
	}
	page, err := session.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if err := page.Close(); err != nil {
		t.Fatalf("page Close: %v", err)
	}

	waitCtx, waitCancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer waitCancel()
	if _, err := accounts.Acquire(waitCtx, "account-a"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second Acquire error = %v, want DeadlineExceeded while first lease is held", err)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("session Close: %v", err)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("second session Close: %v", err)
	}

	second, err := accounts.Acquire(ctx, "account-a")
	if err != nil {
		t.Fatalf("Acquire after release: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatalf("second session Close: %v", err)
	}
}

func TestAccountManagerNotFoundAndUnregister(t *testing.T) {
	manager, err := NewManager(ManagerOptions{UserDataRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer manager.Close()
	accounts, err := NewAccountManager(manager)
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	if _, err := accounts.Acquire(context.Background(), "missing"); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("Acquire missing error = %v, want ErrAccountNotFound", err)
	}
	if err := accounts.Register(Account{ID: "account-a", Profile: "profile-a"}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	profile, err := accounts.Profile("account-a")
	if err != nil || profile != "profile-a" {
		t.Fatalf("Profile = %q, err = %v", profile, err)
	}
	if err := accounts.Unregister("account-a"); err != nil {
		t.Fatalf("Unregister: %v", err)
	}
	if _, err := accounts.Profile("account-a"); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("Profile after Unregister error = %v, want ErrAccountNotFound", err)
	}
}
