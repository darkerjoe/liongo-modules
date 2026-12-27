// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: identity/identity
// +----------------------------------------------------------------------
// Package identity provides identity and authentication primitives for Liongo.
//
// The package is deliberately limited to identity, authentication, password
// security, sessions, OAuth/OIDC, MFA, account status, and audit hooks.
// Organizations, tenants, roles, invitations, and approvals are application
// concerns; applications map an authenticated Identity to a core.Principal via
// a PrincipalResolver.
package identity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/darkerjoe/liongo/core"
)

// UserStatus is the state of an identity record.
type UserStatus string

const (
	UserActive   UserStatus = "active"
	UserLocked   UserStatus = "locked"
	UserDisabled UserStatus = "disabled"
)

var (
	ErrNotFound           = errors.New("identity: not found")
	ErrConflict           = errors.New("identity: conflict")
	ErrInvalidInput       = errors.New("identity: invalid input")
	ErrInvalidCredentials = errors.New("identity: invalid credentials")
	ErrUnavailable        = errors.New("identity: unavailable")
)

// dummyPasswordHash is a valid PBKDF2 hash used to keep authentication work
// comparable when a user record is absent or has no password hash.
const dummyPasswordHash = "pbkdf2-sha256$600000$McBM83HP+ECOJNUzLVo5hA$1XDn2cT0aaravDUqY6laxfGceln9lHMvcQx5I9w8Xdo" // #nosec G101 -- fixed dummy hash for constant-time comparison

func verifyDummyPassword(password string) {
	if password == "" {
		return
	}
	_, _ = VerifyPassword(dummyPasswordHash, password)
}

// User is an identity record. It does not carry organizations, roles, tenants,
// or business profile data.
type User struct {
	ID            string
	Username      string
	Email         string
	PasswordHash  string
	Status        UserStatus
	EmailVerified bool
	MFAEnabled    bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Store is the persistence boundary for identity records, implemented by the
// application.
type Store interface {
	CreateUser(ctx context.Context, user User) (User, error)
	UpdateUser(ctx context.Context, user User) error
	FindUserByID(ctx context.Context, id string) (User, error)
	FindUserByUsername(ctx context.Context, username string) (User, error)
	FindUserByEmail(ctx context.Context, email string) (User, error)
}

// AuthMethod identifies how an Identity was authenticated.
type AuthMethod string

const (
	AuthPassword AuthMethod = "password"
	AuthOAuth    AuthMethod = "oauth"
)

// Identity is the subject produced by a successful authentication. It is not
// a core.Principal.
type Identity struct {
	// SubjectID is the subject identifier in the authentication source. For
	// password authentication it is usually the same as UserID; for OAuth it
	// is the issuer-scoped subject returned by the verifier.
	SubjectID string
	// UserID is the local User record ID; it may be empty when the identity is
	// not linked to a local user.
	UserID   string
	Username string
	Email    string
	Method   AuthMethod
	Issuer   string
	Scopes   []string
	Claims   map[string]any
}

// PrincipalResolver maps an authenticated identity to a framework Principal.
// The implementation decides tenant, organization, sub-account and scope
// semantics. It is called synchronously and must honor ctx.
type PrincipalResolver interface {
	Resolve(ctx context.Context, identity Identity) (core.Principal, error)
}

// Options configures a Service.
type Options struct {
	Store    Store
	Resolver PrincipalResolver
	Logger   *slog.Logger // optional; nil discards logs
}

// Authenticated is the result of a successful authentication.
type Authenticated struct {
	Identity  Identity
	Principal core.Principal
}

// Service orchestrates identity authentication.
type Service struct {
	store    Store
	resolver PrincipalResolver
	logger   *slog.Logger
}

// New validates required dependencies and creates a Service.
func New(opts Options) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("identity: Store is required")
	}
	if opts.Resolver == nil {
		return nil, errors.New("identity: PrincipalResolver is required")
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Service{
		store:    opts.Store,
		resolver: opts.Resolver,
		logger:   logger,
	}, nil
}

// AuthenticatePassword authenticates a username or email and password.
//
// Unknown users, wrong passwords, locked accounts and disabled accounts all
// return ErrInvalidCredentials so callers cannot enumerate accounts. Passwords
// and stored password hashes are never logged.
func (s *Service) AuthenticatePassword(ctx context.Context, identifier, password string) (Authenticated, error) {
	if err := ctx.Err(); err != nil {
		return Authenticated{}, err
	}
	if identifier == "" || password == "" {
		s.authFailed(AuthPassword)
		return Authenticated{}, ErrInvalidCredentials
	}

	user, err := s.findUser(ctx, identifier)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			verifyDummyPassword(password)
			s.authFailed(AuthPassword)
			return Authenticated{}, ErrInvalidCredentials
		}
		return Authenticated{}, err
	}
	if user.ID == "" {
		return Authenticated{}, fmt.Errorf("%w: store returned a user without an ID", ErrUnavailable)
	}
	if user.PasswordHash == "" {
		verifyDummyPassword(password)
		s.authFailed(AuthPassword)
		return Authenticated{}, ErrInvalidCredentials
	}

	matched, err := VerifyPassword(user.PasswordHash, password)
	if err != nil {
		return Authenticated{}, fmt.Errorf("%w: stored password hash is invalid: %w", ErrUnavailable, err)
	}
	if err := ctx.Err(); err != nil {
		return Authenticated{}, err
	}
	if !matched || user.Status != UserActive {
		s.authFailed(AuthPassword)
		return Authenticated{}, ErrInvalidCredentials
	}

	identity := Identity{
		SubjectID: user.ID,
		UserID:    user.ID,
		Username:  user.Username,
		Email:     user.Email,
		Method:    AuthPassword,
	}
	principal, err := s.ResolvePrincipal(ctx, identity)
	if err != nil {
		return Authenticated{}, err
	}
	s.authSucceeded(AuthPassword)
	return Authenticated{Identity: identity, Principal: principal}, nil
}

// AuthenticateOAuth verifies a bearer token through core.OAuth and resolves the
// resulting identity. The bearer token is passed to the verifier and is never
// logged.
func (s *Service) AuthenticateOAuth(ctx context.Context, verifier core.OAuth, request core.OAuthRequest) (Authenticated, error) {
	if err := ctx.Err(); err != nil {
		return Authenticated{}, err
	}
	if verifier == nil {
		return Authenticated{}, fmt.Errorf("%w: OAuth verifier is required", ErrInvalidInput)
	}

	verified, err := verifier.Verify(ctx, request)
	if err != nil {
		s.authFailed(AuthOAuth)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Authenticated{}, ctxErr
		}
		switch {
		case errors.Is(err, core.ErrOAuthTokenInvalid), errors.Is(err, core.ErrOAuthScopeMissing):
			return Authenticated{}, fmt.Errorf("%w: %w", ErrInvalidCredentials, err)
		case errors.Is(err, core.ErrOAuthUnavailable):
			return Authenticated{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
		default:
			return Authenticated{}, fmt.Errorf("%w: oauth verify: %w", ErrUnavailable, err)
		}
	}
	if err := ctx.Err(); err != nil {
		return Authenticated{}, err
	}
	if verified.Subject == "" {
		s.authFailed(AuthOAuth)
		return Authenticated{}, fmt.Errorf("%w: oauth subject is empty", ErrInvalidCredentials)
	}

	identity := Identity{
		SubjectID: verified.Subject,
		Method:    AuthOAuth,
		Issuer:    verified.Issuer,
		Scopes:    slices.Clone(verified.Scopes),
		Claims:    maps.Clone(verified.Claims),
	}
	principal, err := s.ResolvePrincipal(ctx, identity)
	if err != nil {
		return Authenticated{}, err
	}
	s.authSucceeded(AuthOAuth)
	return Authenticated{Identity: identity, Principal: principal}, nil
}

// ResolvePrincipal delegates to the configured PrincipalResolver and rejects a
// principal without a subject.
func (s *Service) ResolvePrincipal(ctx context.Context, identity Identity) (core.Principal, error) {
	if err := ctx.Err(); err != nil {
		return core.Principal{}, err
	}
	principal, err := s.resolver.Resolve(ctx, identity)
	if err != nil {
		return core.Principal{}, fmt.Errorf("identity: resolve principal: %w", err)
	}
	if principal.SubjectID == "" {
		return core.Principal{}, fmt.Errorf("%w: resolver returned an empty principal subject", ErrUnavailable)
	}
	return principal, nil
}

func (s *Service) findUser(ctx context.Context, identifier string) (User, error) {
	user, err := s.store.FindUserByUsername(ctx, identifier)
	if err == nil {
		return user, nil
	}
	if !errors.Is(err, ErrNotFound) {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return User{}, ctxErr
		}
		return User{}, fmt.Errorf("%w: find user by username: %w", ErrUnavailable, err)
	}

	user, err = s.store.FindUserByEmail(ctx, identifier)
	if err == nil {
		return user, nil
	}
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrNotFound
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return User{}, ctxErr
	}
	return User{}, fmt.Errorf("%w: find user by email: %w", ErrUnavailable, err)
}

func (s *Service) authSucceeded(method AuthMethod) {
	s.logger.Debug("identity: authentication succeeded", "method", string(method))
}

func (s *Service) authFailed(method AuthMethod) {
	s.logger.Debug("identity: authentication failed", "method", string(method))
}
