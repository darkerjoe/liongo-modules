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

// errNotImplemented marks public methods whose behavior belongs to T-003.
var errNotImplemented = errors.New("identity: not implemented")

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
//
// The authentication methods are intentionally not implemented until T-003;
// the public signatures are frozen by ADR-0006 and design/identity-api.md.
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
// TODO(T-003): implement the password flow described in design/identity-api.md.
func (s *Service) AuthenticatePassword(ctx context.Context, identifier, password string) (Authenticated, error) {
	return Authenticated{}, fmt.Errorf("%w: AuthenticatePassword (T-003)", errNotImplemented)
}

// AuthenticateOAuth verifies a bearer token through core.OAuth and resolves the
// resulting identity.
//
// TODO(T-003): implement the OAuth flow described in design/identity-api.md.
func (s *Service) AuthenticateOAuth(ctx context.Context, verifier core.OAuth, request core.OAuthRequest) (Authenticated, error) {
	return Authenticated{}, fmt.Errorf("%w: AuthenticateOAuth (T-003)", errNotImplemented)
}

// ResolvePrincipal delegates to the configured PrincipalResolver.
func (s *Service) ResolvePrincipal(ctx context.Context, identity Identity) (core.Principal, error) {
	return s.resolver.Resolve(ctx, identity)
}
