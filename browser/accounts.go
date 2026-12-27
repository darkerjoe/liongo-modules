// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: browser/accounts
// +----------------------------------------------------------------------
package browser

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Account is a named persistent browser account managed by AccountManager.
type Account struct {
	ID      string
	Profile string
	Label   string
}

// AccountManager is a high-level registry for persistent accounts. It maps
// account IDs to Profile names, serializes acquisition per account, and
// delegates browser lifetime/pooling to the Manager.
type AccountManager struct {
	manager *Manager

	mu           sync.Mutex
	accounts     map[string]Account
	accountLocks map[string]chan struct{}
	profileOwner map[string]string
	closed       bool
}

// NewAccountManager creates an account registry backed by manager.
func NewAccountManager(manager *Manager) (*AccountManager, error) {
	if manager == nil {
		return nil, errors.New("browser: Manager is required")
	}
	return &AccountManager{
		manager:      manager,
		accounts:     make(map[string]Account),
		accountLocks: make(map[string]chan struct{}),
		profileOwner: make(map[string]string),
	}, nil
}

// Register adds an account. Account IDs and Profile names must be unique.
func (a *AccountManager) Register(account Account) error {
	if account.ID == "" {
		return fmt.Errorf("%w: account ID is required", ErrInvalidInput)
	}
	if account.Profile == "" || !validProfileName(account.Profile) {
		return fmt.Errorf("%w: %q", ErrInvalidProfile, account.Profile)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return ErrClosed
	}
	if _, exists := a.accounts[account.ID]; exists {
		return fmt.Errorf("%w: %q", ErrAccountExists, account.ID)
	}
	if owner, exists := a.profileOwner[account.Profile]; exists {
		return fmt.Errorf("%w: profile %q is already used by account %q", ErrAccountExists, account.Profile, owner)
	}
	a.accounts[account.ID] = account
	a.profileOwner[account.Profile] = account.ID
	if _, exists := a.accountLocks[account.ID]; !exists {
		a.accountLocks[account.ID] = make(chan struct{}, 1)
	}
	return nil
}

// Unregister removes an account. Existing AccountSessions remain valid until
// they are closed.
func (a *AccountManager) Unregister(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	account, exists := a.accounts[id]
	if !exists {
		return ErrAccountNotFound
	}
	delete(a.accounts, id)
	delete(a.profileOwner, account.Profile)
	return nil
}

// List returns accounts sorted by ID.
func (a *AccountManager) List() []Account {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Account, 0, len(a.accounts))
	for _, account := range a.accounts {
		out = append(out, account)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Profile returns the Profile name for an account.
func (a *AccountManager) Profile(id string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	account, exists := a.accounts[id]
	if !exists {
		return "", ErrAccountNotFound
	}
	return account.Profile, nil
}

// Acquire serializes per-account access and returns a leased AccountSession.
// The session must be closed to release the account lock and Context lease.
func (a *AccountManager) Acquire(ctx context.Context, id string) (*AccountSession, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil, ErrClosed
	}
	account, exists := a.accounts[id]
	lock := a.accountLocks[id]
	a.mu.Unlock()
	if !exists {
		return nil, ErrAccountNotFound
	}
	select {
	case lock <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	// The account could have been unregistered while waiting for the lock.
	a.mu.Lock()
	current, exists := a.accounts[id]
	a.mu.Unlock()
	if !exists || current.Profile != account.Profile {
		<-lock
		return nil, ErrAccountNotFound
	}

	session, err := a.manager.acquireSession(ctx, account.Profile)
	if err != nil {
		<-lock
		return nil, err
	}
	contextLease := &Context{
		manager: a.manager,
		logger:  a.manager.logger,
		session: session,
		pages:   make(map[*Page]struct{}),
	}
	return &AccountSession{
		manager: a.manager,
		account: account,
		lock:    lock,
		context: contextLease,
	}, nil
}

// Close marks the registry closed. Existing sessions continue until closed.
func (a *AccountManager) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	return nil
}

// AccountSession is an exclusive lease for one account.
type AccountSession struct {
	manager *Manager
	account Account
	lock    chan struct{}
	context *Context

	closeOnce sync.Once
	closeErr  error
}

// Account returns the account metadata.
func (s *AccountSession) Account() Account {
	return s.account
}

// NewPage creates a page in the account's browser session.
func (s *AccountSession) NewPage(ctx context.Context) (*Page, error) {
	if s.context == nil {
		return nil, ErrClosed
	}
	return s.context.NewPage(ctx)
}

// Close closes the Context lease and releases the per-account lock.
func (s *AccountSession) Close() error {
	s.closeOnce.Do(func() {
		if s.context != nil {
			s.closeErr = s.context.Close()
		}
		if s.lock != nil {
			<-s.lock
		}
	})
	return s.closeErr
}
