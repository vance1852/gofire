package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vance1852/gofire/internal/platform"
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
	ErrStoreUnavailable   = errors.New("authentication store unavailable")
	ErrInvalidConfig      = errors.New("authentication configuration invalid")
)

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
	PasswordHash string
	Active       bool
}

type SessionRecord struct {
	Principal
	RevokedAt *time.Time
	Active    bool
}

type Store interface {
	FindAccountByUsername(context.Context, string) (AccountRecord, error)
	CreateSession(context.Context, string, int64, time.Time) error
	FindSession(context.Context, string) (SessionRecord, error)
	RevokeSession(context.Context, string, int64, time.Time) (bool, error)
}

type LoginResult struct {
	Token     string
	Principal Principal
	ExpiresAt time.Time
}

type Service struct {
	Store      Store
	SessionTTL time.Duration
	Clock      platform.Clock
	newToken   func() string
}

func NewService(store Store, sessionTTL time.Duration, clock platform.Clock) Service {
	return Service{Store: store, SessionTTL: sessionTTL, Clock: clock}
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
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(value)); err != nil {
		return ErrInvalidCredentials
	}
	return nil
}

func (s Service) Login(ctx context.Context, username, password string) (LoginResult, error) {
	if s.Store == nil || s.SessionTTL <= 0 || s.Clock == nil {
		return LoginResult{}, ErrInvalidConfig
	}
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return LoginResult{}, ErrInvalidCredentials
	}
	account, err := s.Store.FindAccountByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) {
			return LoginResult{}, ErrInvalidCredentials
		}
		return LoginResult{}, err
	}
	if err := VerifyPassword(account.PasswordHash, password); err != nil {
		return LoginResult{}, err
	}
	if !account.Active {
		return LoginResult{}, ErrAccountInactive
	}
	now := s.Clock.Now().UTC()
	token := uuid.NewString()
	if s.newToken != nil {
		token = s.newToken()
	}
	if _, err := uuid.Parse(token); err != nil {
		return LoginResult{}, fmt.Errorf("%w: token generator returned an invalid UUID", ErrInvalidConfig)
	}
	expiresAt := now.Add(s.SessionTTL)
	if err := s.Store.CreateSession(ctx, token, account.UserID, expiresAt); err != nil {
		return LoginResult{}, err
	}
	principal := account.Principal
	principal.SessionID = token
	principal.ExpiresAt = expiresAt
	return LoginResult{Token: token, Principal: principal, ExpiresAt: expiresAt}, nil
}

func (s Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	if s.Store == nil || s.Clock == nil {
		return Principal{}, ErrInvalidConfig
	}
	token = strings.TrimSpace(token)
	if _, err := uuid.Parse(token); err != nil {
		return Principal{}, ErrSessionNotFound
	}
	session, err := s.Store.FindSession(ctx, token)
	if err != nil {
		return Principal{}, err
	}
	if err := sessionStatus(session, s.Clock.Now().UTC()); err != nil {
		return Principal{}, err
	}
	return session.Principal, nil
}

func (s Service) Logout(ctx context.Context, principal Principal) error {
	if s.Store == nil || s.Clock == nil {
		return ErrInvalidConfig
	}
	if principal.UserID < 1 {
		return ErrSessionNotFound
	}
	if _, err := uuid.Parse(principal.SessionID); err != nil {
		return ErrSessionNotFound
	}
	now := s.Clock.Now().UTC()
	revoked, err := s.Store.RevokeSession(ctx, principal.SessionID, principal.UserID, now)
	if err != nil {
		return err
	}
	if revoked {
		return nil
	}

	// A zero-row update is not a successful logout. Reloading classifies a
	// concurrent revocation, expiry, or account deactivation for the caller.
	session, err := s.Store.FindSession(ctx, principal.SessionID)
	if err != nil {
		return err
	}
	if session.UserID != principal.UserID {
		return ErrSessionNotFound
	}
	if err := sessionStatus(session, now); err != nil {
		return err
	}
	return ErrSessionNotFound
}

func sessionStatus(session SessionRecord, now time.Time) error {
	if session.RevokedAt != nil {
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
