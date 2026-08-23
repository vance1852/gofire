package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type Role string

const (
	RoleOperator    Role = "operator"
	RoleCompliance  Role = "compliance"
	RoleMaintenance Role = "maintenance"
	RoleAdmin       Role = "admin"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrAccountNotFound    = errors.New("account not found")
	ErrSessionNotFound    = errors.New("session not found")
	ErrSessionExpired     = errors.New("session expired")
	ErrSessionRevoked     = errors.New("session revoked")
	ErrAccountInactive    = errors.New("account inactive")
	ErrRateLimited        = errors.New("authentication rate limited")
	ErrStoreUnavailable   = errors.New("authentication store unavailable")
	ErrInvalidConfig      = errors.New("authentication configuration invalid")
)

type RateLimitError struct {
	RetryAfter time.Duration
}

func (e RateLimitError) Error() string { return ErrRateLimited.Error() }
func (e RateLimitError) Unwrap() error { return ErrRateLimited }

type Principal struct {
	UserID    int64
	PlantID   int64
	Username  string
	Role      Role
	SessionID string
	ExpiresAt time.Time
}

type AccountRecord struct {
	Principal
	PasswordHash     string
	Active           bool
	AuthVersion      int64
	SessionExpiresAt time.Time
}

type SessionRecord struct {
	Principal
	RevokedAt          *time.Time
	Active             bool
	SessionAuthVersion int64
	AccountAuthVersion int64
	ObservedAt         time.Time
}

type LoginPolicy struct {
	MaxFailures int
	Window      time.Duration
	BlockFor    time.Duration
}

func DefaultLoginPolicy() LoginPolicy {
	return LoginPolicy{MaxFailures: 5, Window: 15 * time.Minute, BlockFor: 15 * time.Minute}
}

func (p LoginPolicy) valid() bool {
	return p.MaxFailures > 0 && p.Window > 0 && p.BlockFor > 0
}

type LoginCommand struct {
	Username   string
	Password   string
	Token      string
	SessionTTL time.Duration
	Policy     LoginPolicy
}

type CleanupResult struct {
	Sessions      int64
	LoginAttempts int64
}

type Store interface {
	AuthenticateAccountAndCreateSession(context.Context, LoginCommand) (AccountRecord, error)
	FindSession(context.Context, string) (SessionRecord, error)
	RevokeSession(context.Context, string, int64) (bool, error)
	SetAccountActive(context.Context, int64, bool) error
	RevokeAllSessions(context.Context, int64) error
	CleanupAuthenticationState(context.Context, time.Duration, int) (CleanupResult, error)
}

type LoginResult struct {
	Token     string
	Principal Principal
	ExpiresAt time.Time
}

type Service struct {
	Store       Store
	SessionTTL  time.Duration
	LoginPolicy LoginPolicy
	newToken    func() string
}

func NewService(store Store, sessionTTL time.Duration) Service {
	return Service{
		Store:       store,
		SessionTTL:  sessionTTL,
		LoginPolicy: DefaultLoginPolicy(),
	}
}

func HashPassword(value string) (string, error) {
	if err := ValidatePassword(value); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(value), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

func VerifyPassword(hash, value string) error {
	if !validLoginPassword(value) {
		return ErrInvalidCredentials
	}
	valid, _ := verifyStoredPassword(hash, value)
	if !valid {
		return ErrInvalidCredentials
	}
	return nil
}

func (s Service) Login(ctx context.Context, username, password string) (LoginResult, error) {
	if s.Store == nil || s.SessionTTL <= 0 || !s.LoginPolicy.valid() {
		return LoginResult{}, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return LoginResult{}, err
	}
	username = strings.TrimSpace(username)
	if username == "" || len(username) > 256 || !validLoginPassword(password) {
		return LoginResult{}, ErrInvalidCredentials
	}
	token := uuid.NewString()
	if s.newToken != nil {
		token = s.newToken()
	}
	if _, err := uuid.Parse(token); err != nil {
		return LoginResult{}, fmt.Errorf("%w: token generator returned an invalid UUID", ErrInvalidConfig)
	}
	account, err := s.Store.AuthenticateAccountAndCreateSession(ctx, LoginCommand{
		Username:   username,
		Password:   password,
		Token:      token,
		SessionTTL: s.SessionTTL,
		Policy:     s.LoginPolicy,
	})
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) {
			return LoginResult{}, ErrInvalidCredentials
		}
		return LoginResult{}, err
	}
	if account.SessionExpiresAt.IsZero() {
		return LoginResult{}, fmt.Errorf("%w: store returned an empty session expiry", ErrStoreUnavailable)
	}
	expiresAt := account.SessionExpiresAt.UTC()
	principal := account.Principal
	principal.SessionID = token
	principal.ExpiresAt = expiresAt
	return LoginResult{Token: token, Principal: principal, ExpiresAt: expiresAt}, nil
}

func (s Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	if s.Store == nil {
		return Principal{}, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return Principal{}, err
	}
	parsedToken, err := uuid.Parse(strings.TrimSpace(token))
	if err != nil {
		return Principal{}, ErrSessionNotFound
	}
	session, err := s.Store.FindSession(ctx, parsedToken.String())
	if err != nil {
		return Principal{}, err
	}
	if session.ObservedAt.IsZero() {
		return Principal{}, fmt.Errorf("%w: store returned an empty observation time", ErrStoreUnavailable)
	}
	if err := sessionStatus(session, session.ObservedAt.UTC()); err != nil {
		return Principal{}, err
	}
	return session.Principal, nil
}

func (s Service) Logout(ctx context.Context, principal Principal) error {
	if s.Store == nil {
		return ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if principal.UserID < 1 {
		return ErrSessionNotFound
	}
	if _, err := uuid.Parse(principal.SessionID); err != nil {
		return ErrSessionNotFound
	}
	revoked, err := s.Store.RevokeSession(ctx, principal.SessionID, principal.UserID)
	if err != nil {
		return err
	}
	if revoked {
		return nil
	}

	session, err := s.Store.FindSession(ctx, principal.SessionID)
	if err != nil {
		return err
	}
	if session.UserID != principal.UserID {
		return ErrSessionNotFound
	}
	if session.ObservedAt.IsZero() {
		return fmt.Errorf("%w: store returned an empty observation time", ErrStoreUnavailable)
	}
	if err := sessionStatus(session, session.ObservedAt.UTC()); err != nil {
		return err
	}
	return ErrSessionNotFound
}

func (s Service) SetAccountActive(ctx context.Context, userID int64, active bool) error {
	if s.Store == nil || userID < 1 {
		return ErrInvalidConfig
	}
	return s.Store.SetAccountActive(ctx, userID, active)
}

func (s Service) RevokeAllSessions(ctx context.Context, userID int64) error {
	if s.Store == nil || userID < 1 {
		return ErrInvalidConfig
	}
	return s.Store.RevokeAllSessions(ctx, userID)
}

func (s Service) CleanupAuthenticationState(ctx context.Context, retention time.Duration, limit int) (CleanupResult, error) {
	if s.Store == nil || retention <= 0 || limit < 1 {
		return CleanupResult{}, ErrInvalidConfig
	}
	return s.Store.CleanupAuthenticationState(ctx, retention, limit)
}

func sessionStatus(session SessionRecord, now time.Time) error {
	if session.RevokedAt != nil || session.SessionAuthVersion != session.AccountAuthVersion {
		return ErrSessionRevoked
	}
	if !now.Before(session.ExpiresAt) {
		return ErrSessionExpired
	}
	if !session.Active {
		return ErrAccountInactive
	}
	return nil
}

type principalKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
