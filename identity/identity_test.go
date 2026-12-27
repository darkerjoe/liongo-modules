// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: identity/identity_test
// +----------------------------------------------------------------------
package identity

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/darkerjoe/liongo/core"
)

type memoryStore struct {
	users   map[string]User
	findErr error
}

func newMemoryStore(users ...User) *memoryStore {
	store := &memoryStore{users: make(map[string]User, len(users))}
	for _, user := range users {
		store.users[user.ID] = user
	}
	return store
}

func (s *memoryStore) CreateUser(ctx context.Context, user User) (User, error) {
	if err := ctx.Err(); err != nil {
		return User{}, err
	}
	if s.users == nil {
		s.users = make(map[string]User)
	}
	if _, exists := s.users[user.ID]; exists {
		return User{}, ErrConflict
	}
	s.users[user.ID] = user
	return user, nil
}

func (s *memoryStore) UpdateUser(ctx context.Context, user User) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, exists := s.users[user.ID]; !exists {
		return ErrNotFound
	}
	s.users[user.ID] = user
	return nil
}

func (s *memoryStore) FindUserByID(ctx context.Context, id string) (User, error) {
	if err := ctx.Err(); err != nil {
		return User{}, err
	}
	if s.findErr != nil {
		return User{}, s.findErr
	}
	user, ok := s.users[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return user, nil
}

func (s *memoryStore) FindUserByUsername(ctx context.Context, username string) (User, error) {
	if err := ctx.Err(); err != nil {
		return User{}, err
	}
	if s.findErr != nil {
		return User{}, s.findErr
	}
	for _, user := range s.users {
		if user.Username == username {
			return user, nil
		}
	}
	return User{}, ErrNotFound
}

func (s *memoryStore) FindUserByEmail(ctx context.Context, email string) (User, error) {
	if err := ctx.Err(); err != nil {
		return User{}, err
	}
	if s.findErr != nil {
		return User{}, s.findErr
	}
	for _, user := range s.users {
		if user.Email == email {
			return user, nil
		}
	}
	return User{}, ErrNotFound
}

type resolverFunc func(context.Context, Identity) (core.Principal, error)

func (f resolverFunc) Resolve(ctx context.Context, identity Identity) (core.Principal, error) {
	return f(ctx, identity)
}

type oauthVerifierFunc func(context.Context, core.OAuthRequest) (core.OAuthIdentity, error)

func (f oauthVerifierFunc) Verify(ctx context.Context, request core.OAuthRequest) (core.OAuthIdentity, error) {
	return f(ctx, request)
}

func testUser(t *testing.T, password string) User {
	t.Helper()
	hash, err := hashPassword(password, 1000)
	if err != nil {
		t.Fatalf("hashPassword: %v", err)
	}
	return User{
		ID:           "user-1",
		Username:     "alice",
		Email:        "alice@example.com",
		PasswordHash: hash,
		Status:       UserActive,
	}
}

func testService(t *testing.T, store Store, resolver PrincipalResolver, logger *slog.Logger) *Service {
	t.Helper()
	service, err := New(Options{Store: store, Resolver: resolver, Logger: logger})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return service
}

func TestNewRequiresStoreAndResolver(t *testing.T) {
	resolver := resolverFunc(func(context.Context, Identity) (core.Principal, error) {
		return core.Principal{SubjectID: "principal-1"}, nil
	})
	if _, err := New(Options{Resolver: resolver}); err == nil {
		t.Fatal("New succeeded without a Store")
	}
	if _, err := New(Options{Store: newMemoryStore()}); err == nil {
		t.Fatal("New succeeded without a PrincipalResolver")
	}
	if _, err := New(Options{Store: newMemoryStore(), Resolver: resolver}); err != nil {
		t.Fatalf("New with valid options: %v", err)
	}
}

func TestAuthenticatePasswordSuccess(t *testing.T) {
	user := testUser(t, "correct horse battery staple")
	store := newMemoryStore(user)

	var resolved Identity
	resolver := resolverFunc(func(_ context.Context, identity Identity) (core.Principal, error) {
		resolved = identity
		return core.Principal{
			SubjectID:    "principal-1",
			HomeTenantID: "tenant-1",
			Scopes:       []string{"profile:read"},
		}, nil
	})
	service := testService(t, store, resolver, nil)

	authenticated, err := service.AuthenticatePassword(context.Background(), "alice", "correct horse battery staple")
	if err != nil {
		t.Fatalf("AuthenticatePassword: %v", err)
	}
	if authenticated.Identity.SubjectID != user.ID || authenticated.Identity.UserID != user.ID {
		t.Fatalf("unexpected identity: %+v", authenticated.Identity)
	}
	if authenticated.Identity.Method != AuthPassword {
		t.Fatalf("method = %q, want %q", authenticated.Identity.Method, AuthPassword)
	}
	if authenticated.Identity.Username != user.Username || authenticated.Identity.Email != user.Email {
		t.Fatalf("unexpected identity profile: %+v", authenticated.Identity)
	}
	if resolved.UserID != user.ID || resolved.Username != user.Username {
		t.Fatalf("resolver received unexpected identity: %+v", resolved)
	}
	if authenticated.Principal.SubjectID != "principal-1" || authenticated.Principal.HomeTenantID != "tenant-1" {
		t.Fatalf("unexpected principal: %+v", authenticated.Principal)
	}
}

func TestAuthenticatePasswordByEmail(t *testing.T) {
	user := testUser(t, "correct horse battery staple")
	store := newMemoryStore(user)
	resolver := resolverFunc(func(context.Context, Identity) (core.Principal, error) {
		return core.Principal{SubjectID: "principal-1"}, nil
	})
	service := testService(t, store, resolver, nil)

	if _, err := service.AuthenticatePassword(context.Background(), user.Email, "correct horse battery staple"); err != nil {
		t.Fatalf("AuthenticatePassword by email: %v", err)
	}
}

func TestAuthenticatePasswordFailures(t *testing.T) {
	password := "correct horse battery staple"
	tests := []struct {
		name       string
		store      func(t *testing.T) *memoryStore
		identifier string
		password   string
	}{
		{
			name:       "unknown user",
			store:      func(t *testing.T) *memoryStore { return newMemoryStore() },
			identifier: "nobody",
			password:   password,
		},
		{
			name:       "wrong password",
			store:      func(t *testing.T) *memoryStore { return newMemoryStore(testUser(t, password)) },
			identifier: "alice",
			password:   "wrong password",
		},
		{
			name:       "empty identifier",
			store:      func(t *testing.T) *memoryStore { return newMemoryStore(testUser(t, password)) },
			identifier: "",
			password:   password,
		},
		{
			name:       "empty password",
			store:      func(t *testing.T) *memoryStore { return newMemoryStore(testUser(t, password)) },
			identifier: "alice",
			password:   "",
		},
		{
			name: "locked account",
			store: func(t *testing.T) *memoryStore {
				user := testUser(t, password)
				user.Status = UserLocked
				return newMemoryStore(user)
			},
			identifier: "alice",
			password:   password,
		},
		{
			name: "disabled account",
			store: func(t *testing.T) *memoryStore {
				user := testUser(t, password)
				user.Status = UserDisabled
				return newMemoryStore(user)
			},
			identifier: "alice",
			password:   password,
		},
		{
			name: "no password hash",
			store: func(t *testing.T) *memoryStore {
				user := testUser(t, password)
				user.PasswordHash = ""
				return newMemoryStore(user)
			},
			identifier: "alice",
			password:   password,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resolver := resolverFunc(func(context.Context, Identity) (core.Principal, error) {
				t.Fatal("resolver must not be called on a failed authentication")
				return core.Principal{}, nil
			})
			service := testService(t, tc.store(t), resolver, nil)
			_, err := service.AuthenticatePassword(context.Background(), tc.identifier, tc.password)
			if !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("error = %v, want ErrInvalidCredentials", err)
			}
		})
	}
}

func TestAuthenticatePasswordStoreFailureIsUnavailable(t *testing.T) {
	store := newMemoryStore()
	store.findErr = errors.New("database is down")
	resolver := resolverFunc(func(context.Context, Identity) (core.Principal, error) {
		t.Fatal("resolver must not be called when the store fails")
		return core.Principal{}, nil
	})
	service := testService(t, store, resolver, nil)

	_, err := service.AuthenticatePassword(context.Background(), "alice", "password")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error = %v, want ErrUnavailable", err)
	}
	if errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("store failure must not be reported as invalid credentials: %v", err)
	}
}

func TestAuthenticatePasswordRejectsInvalidStoredHash(t *testing.T) {
	user := testUser(t, "password")
	user.PasswordHash = "not-a-valid-hash"
	service := testService(t, newMemoryStore(user), resolverFunc(func(context.Context, Identity) (core.Principal, error) {
		return core.Principal{SubjectID: "principal-1"}, nil
	}), nil)

	_, err := service.AuthenticatePassword(context.Background(), "alice", "password")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error = %v, want ErrUnavailable", err)
	}
}

func TestAuthenticatePasswordHonorsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	service := testService(t, newMemoryStore(testUser(t, "password")), resolverFunc(func(context.Context, Identity) (core.Principal, error) {
		t.Fatal("resolver must not be called for a cancelled context")
		return core.Principal{}, nil
	}), nil)

	_, err := service.AuthenticatePassword(ctx, "alice", "password")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestAuthenticatePasswordResolverFailure(t *testing.T) {
	resolverErr := errors.New("resolver is down")
	service := testService(t, newMemoryStore(testUser(t, "password")), resolverFunc(func(context.Context, Identity) (core.Principal, error) {
		return core.Principal{}, resolverErr
	}), nil)

	_, err := service.AuthenticatePassword(context.Background(), "alice", "password")
	if !errors.Is(err, resolverErr) {
		t.Fatalf("error = %v, want resolver error", err)
	}
}

func TestResolvePrincipalRejectsEmptySubject(t *testing.T) {
	service := testService(t, newMemoryStore(), resolverFunc(func(context.Context, Identity) (core.Principal, error) {
		return core.Principal{}, nil
	}), nil)

	_, err := service.ResolvePrincipal(context.Background(), Identity{SubjectID: "user-1"})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error = %v, want ErrUnavailable", err)
	}
}

func TestAuthenticateOAuthSuccess(t *testing.T) {
	claims := map[string]any{"tenant": "tenant-1", "role": "editor"}
	var resolved Identity
	resolver := resolverFunc(func(_ context.Context, identity Identity) (core.Principal, error) {
		resolved = identity
		return core.Principal{SubjectID: "principal-oauth"}, nil
	})
	verifier := oauthVerifierFunc(func(_ context.Context, request core.OAuthRequest) (core.OAuthIdentity, error) {
		if request.Token != "token-1" {
			t.Fatalf("verifier received token %q, want token-1", request.Token)
		}
		return core.OAuthIdentity{
			Subject:  "oauth-subject",
			TenantID: "tenant-1",
			Issuer:   "issuer-1",
			Scopes:   []string{"publish"},
			Claims:   claims,
		}, nil
	})
	service := testService(t, newMemoryStore(), resolver, nil)

	authenticated, err := service.AuthenticateOAuth(context.Background(), verifier, core.OAuthRequest{
		Token:    "token-1",
		Audience: "liongo",
		Scopes:   []string{"publish"},
	})
	if err != nil {
		t.Fatalf("AuthenticateOAuth: %v", err)
	}
	if authenticated.Identity.SubjectID != "oauth-subject" || authenticated.Identity.Issuer != "issuer-1" {
		t.Fatalf("unexpected identity: %+v", authenticated.Identity)
	}
	if authenticated.Identity.Method != AuthOAuth || authenticated.Identity.UserID != "" {
		t.Fatalf("unexpected identity method/user id: %+v", authenticated.Identity)
	}
	if len(authenticated.Identity.Scopes) != 1 || authenticated.Identity.Scopes[0] != "publish" {
		t.Fatalf("unexpected scopes: %+v", authenticated.Identity.Scopes)
	}
	if authenticated.Identity.Claims["tenant"] != "tenant-1" {
		t.Fatalf("unexpected claims: %+v", authenticated.Identity.Claims)
	}
	if resolved.SubjectID != "oauth-subject" {
		t.Fatalf("resolver received unexpected identity: %+v", resolved)
	}
	if authenticated.Principal.SubjectID != "principal-oauth" {
		t.Fatalf("unexpected principal: %+v", authenticated.Principal)
	}

	// Identity owns its cloned maps/slices and cannot mutate the verifier data.
	authenticated.Identity.Claims["tenant"] = "mutated"
	authenticated.Identity.Scopes[0] = "mutated"
	if claims["tenant"] != "tenant-1" {
		t.Fatal("identity claims share the verifier map")
	}
}

func TestAuthenticateOAuthFailures(t *testing.T) {
	tests := []struct {
		name     string
		verifier core.OAuth
		ctx      context.Context
		want     error
	}{
		{
			name: "nil verifier",
			want: ErrInvalidInput,
		},
		{
			name: "invalid token",
			verifier: oauthVerifierFunc(func(context.Context, core.OAuthRequest) (core.OAuthIdentity, error) {
				return core.OAuthIdentity{}, core.ErrOAuthTokenInvalid
			}),
			want: ErrInvalidCredentials,
		},
		{
			name: "missing scope",
			verifier: oauthVerifierFunc(func(context.Context, core.OAuthRequest) (core.OAuthIdentity, error) {
				return core.OAuthIdentity{}, core.ErrOAuthScopeMissing
			}),
			want: ErrInvalidCredentials,
		},
		{
			name: "verifier unavailable",
			verifier: oauthVerifierFunc(func(context.Context, core.OAuthRequest) (core.OAuthIdentity, error) {
				return core.OAuthIdentity{}, core.ErrOAuthUnavailable
			}),
			want: ErrUnavailable,
		},
		{
			name: "unexpected verifier error",
			verifier: oauthVerifierFunc(func(context.Context, core.OAuthRequest) (core.OAuthIdentity, error) {
				return core.OAuthIdentity{}, errors.New("boom")
			}),
			want: ErrUnavailable,
		},
		{
			name: "empty subject",
			verifier: oauthVerifierFunc(func(context.Context, core.OAuthRequest) (core.OAuthIdentity, error) {
				return core.OAuthIdentity{Issuer: "issuer-1"}, nil
			}),
			want: ErrInvalidCredentials,
		},
		{
			name: "cancelled context",
			ctx: func() context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			}(),
			want: context.Canceled,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := tc.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			service := testService(t, newMemoryStore(), resolverFunc(func(context.Context, Identity) (core.Principal, error) {
				t.Fatal("resolver must not be called on a failed OAuth authentication")
				return core.Principal{}, nil
			}), nil)
			_, err := service.AuthenticateOAuth(ctx, tc.verifier, core.OAuthRequest{Token: "token-1"})
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestAuthenticationDoesNotLogSecrets(t *testing.T) {
	const (
		password = "password-secret-123"
		wrong    = "wrong-password-secret-456"
		token    = "bearer-token-secret-789"
	)
	user := testUser(t, password)
	store := newMemoryStore(user)
	resolver := resolverFunc(func(context.Context, Identity) (core.Principal, error) {
		return core.Principal{SubjectID: "principal-1"}, nil
	})

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	service := testService(t, store, resolver, logger)

	if _, err := service.AuthenticatePassword(context.Background(), "alice", wrong); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: error = %v, want ErrInvalidCredentials", err)
	}
	if _, err := service.AuthenticatePassword(context.Background(), "alice", password); err != nil {
		t.Fatalf("correct password: %v", err)
	}
	verifier := oauthVerifierFunc(func(context.Context, core.OAuthRequest) (core.OAuthIdentity, error) {
		return core.OAuthIdentity{}, core.ErrOAuthTokenInvalid
	})
	if _, err := service.AuthenticateOAuth(context.Background(), verifier, core.OAuthRequest{Token: token}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("invalid token: error = %v, want ErrInvalidCredentials", err)
	}

	output := logs.String()
	for _, secret := range []string{password, wrong, token} {
		if strings.Contains(output, secret) {
			t.Fatalf("authentication log contains secret %q: %s", secret, output)
		}
	}
	if !strings.Contains(output, "identity: authentication failed") {
		t.Fatalf("expected authentication failure logs, got: %s", output)
	}
}
