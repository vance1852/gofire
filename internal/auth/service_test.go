package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const fixedSessionToken = "de48e13b-04bf-4c69-843a-f7a585086bc6"

type contextMarkerKey struct{}

type fakeStore struct {
	account          AccountRecord
	loginErr         error
	session          SessionRecord
	sessionErr       error
	revokeErr        error
	revokeResult     bool
	loginCommand     LoginCommand
	revokedToken     string
	revokedUserID    int64
	foundToken       string
	contextMarker    string
	cleanupResult    CleanupResult
	cleanupErr       error
	cleanupRetention time.Duration
	cleanupLimit     int
}

func (s *fakeStore) captureContext(ctx context.Context) {
	if marker, ok := ctx.Value(contextMarkerKey{}).(string); ok {
		s.contextMarker = marker
	}
}

func (s *fakeStore) AuthenticateAccountAndCreateSession(ctx context.Context, command LoginCommand) (AccountRecord, error) {
	s.captureContext(ctx)
	s.loginCommand = command
	return s.account, s.loginErr
}

func (s *fakeStore) FindSession(ctx context.Context, token string) (SessionRecord, error) {
	s.captureContext(ctx)
	s.foundToken = token
	return s.session, s.sessionErr
}

func (s *fakeStore) RevokeSession(ctx context.Context, token string, userID int64) (bool, error) {
	s.captureContext(ctx)
	s.revokedToken = token
	s.revokedUserID = userID
	return s.revokeResult, s.revokeErr
}

func (s *fakeStore) SetAccountActive(context.Context, int64, bool) error { return nil }
func (s *fakeStore) RevokeAllSessions(context.Context, int64) error      { return nil }
func (s *fakeStore) CleanupAuthenticationState(_ context.Context, retention time.Duration, limit int) (CleanupResult, error) {
	s.cleanupRetention = retention
	s.cleanupLimit = limit
	return s.cleanupResult, s.cleanupErr
}

func TestServiceLoginUsesAtomicStoreBoundaryAndPropagatesContext(t *testing.T) {
	now := time.Date(2031, time.January, 3, 10, 0, 0, 0, time.UTC)
	store := &fakeStore{account: AccountRecord{
		Principal:        Principal{UserID: 7, PlantID: 4, Username: "operator", Role: RoleOperator},
		Active:           true,
		SessionExpiresAt: now.Add(90 * time.Minute),
	}}
	service := NewService(store, 90*time.Minute)
	service.newToken = func() string { return fixedSessionToken }
	ctx := context.WithValue(context.Background(), contextMarkerKey{}, "http-request")

	result, err := service.Login(ctx, " operator ", "a-strong-password")
	if err != nil {
		t.Fatal(err)
	}
	wantExpiry := now.Add(90 * time.Minute)
	if result.Token != fixedSessionToken || !result.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("unexpected result %#v", result)
	}
	if store.loginCommand.Username != "operator" || store.loginCommand.Password != "a-strong-password" ||
		store.loginCommand.Token != fixedSessionToken || store.loginCommand.SessionTTL != 90*time.Minute {
		t.Fatalf("unexpected atomic login command %#v", store.loginCommand)
	}
	if store.contextMarker != "http-request" {
		t.Fatalf("request context was not propagated: %q", store.contextMarker)
	}
}

func TestServiceLoginRejectsMalformedPasswordBeforePersistence(t *testing.T) {
	for _, password := range []string{"", "\xff", strings.Repeat("x", 4097)} {
		store := &fakeStore{}
		service := NewService(store, time.Hour)
		if _, err := service.Login(context.Background(), "operator", password); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("password length=%d error=%v", len(password), err)
		}
		if store.loginCommand.Token != "" {
			t.Fatalf("persistence was called for malformed password length=%d", len(password))
		}
	}
}

func TestServiceLoginForwardsHistoricalPasswordLengthsToAtomicStore(t *testing.T) {
	for _, password := range []string{"short", strings.Repeat("historical-secret", 8)} {
		store := &fakeStore{account: AccountRecord{
			Principal:        Principal{UserID: 7, PlantID: 4, Username: "operator", Role: RoleOperator},
			Active:           true,
			SessionExpiresAt: time.Date(2031, time.January, 3, 11, 0, 0, 0, time.UTC),
		}}
		service := NewService(store, time.Hour)
		service.newToken = func() string { return fixedSessionToken }
		if _, err := service.Login(context.Background(), "operator", password); err != nil {
			t.Fatalf("historical password length=%d error=%v", len(password), err)
		}
		if store.loginCommand.Password != password {
			t.Fatalf("historical password length=%d was not forwarded", len(password))
		}
	}
}

func TestServiceAuthenticateClassifiesSessionLifecycle(t *testing.T) {
	now := time.Date(2031, time.January, 3, 10, 0, 0, 0, time.UTC)
	revokedAt := now.Add(-time.Minute)
	tests := []struct {
		name    string
		session SessionRecord
		wantErr error
	}{
		{name: "valid", session: SessionRecord{Principal: Principal{UserID: 1, SessionID: fixedSessionToken, ExpiresAt: now.Add(time.Minute)}, Active: true, SessionAuthVersion: 2, AccountAuthVersion: 2, ObservedAt: now}},
		{name: "expired at boundary", session: SessionRecord{Principal: Principal{UserID: 1, SessionID: fixedSessionToken, ExpiresAt: now}, Active: true, SessionAuthVersion: 2, AccountAuthVersion: 2, ObservedAt: now}, wantErr: ErrSessionExpired},
		{name: "revoked", session: SessionRecord{Principal: Principal{UserID: 1, SessionID: fixedSessionToken, ExpiresAt: now.Add(time.Minute)}, RevokedAt: &revokedAt, Active: true, SessionAuthVersion: 2, AccountAuthVersion: 2, ObservedAt: now}, wantErr: ErrSessionRevoked},
		{name: "stale account version", session: SessionRecord{Principal: Principal{UserID: 1, SessionID: fixedSessionToken, ExpiresAt: now.Add(time.Minute)}, Active: true, SessionAuthVersion: 1, AccountAuthVersion: 2, ObservedAt: now}, wantErr: ErrSessionRevoked},
		{name: "inactive", session: SessionRecord{Principal: Principal{UserID: 1, SessionID: fixedSessionToken, ExpiresAt: now.Add(time.Minute)}, SessionAuthVersion: 2, AccountAuthVersion: 2, ObservedAt: now}, wantErr: ErrAccountInactive},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &fakeStore{session: test.session}
			service := NewService(store, time.Hour)
			principal, err := service.Authenticate(context.Background(), fixedSessionToken)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("error=%v want=%v", err, test.wantErr)
			}
			if test.wantErr == nil && principal.UserID != 1 {
				t.Fatalf("principal=%#v", principal)
			}
		})
	}
}

func TestServiceLogoutDoesNotAcceptZeroRowRevocation(t *testing.T) {
	now := time.Date(2031, time.January, 3, 10, 0, 0, 0, time.UTC)
	revokedAt := now.Add(-time.Minute)
	store := &fakeStore{
		revokeResult: false,
		session: SessionRecord{
			Principal:          Principal{UserID: 7, SessionID: fixedSessionToken, ExpiresAt: now.Add(time.Hour)},
			RevokedAt:          &revokedAt,
			Active:             true,
			SessionAuthVersion: 1,
			AccountAuthVersion: 1,
			ObservedAt:         now,
		},
	}
	service := NewService(store, time.Hour)
	principal := Principal{UserID: 7, SessionID: fixedSessionToken}
	if err := service.Logout(context.Background(), principal); !errors.Is(err, ErrSessionRevoked) {
		t.Fatalf("zero-row logout error=%v", err)
	}
	if store.revokedToken != fixedSessionToken || store.revokedUserID != 7 {
		t.Fatalf("unexpected revocation target token=%q user=%d", store.revokedToken, store.revokedUserID)
	}
}

func TestServicePreservesCanceledContext(t *testing.T) {
	store := &fakeStore{}
	service := NewService(store, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.Login(ctx, "operator", "a-strong-password"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}
	if store.loginCommand.Token != "" {
		t.Fatal("store was called after cancellation")
	}
}

func TestServiceCanonicalizesParsedSessionTokens(t *testing.T) {
	now := time.Date(2031, time.January, 3, 10, 0, 0, 0, time.UTC)
	store := &fakeStore{session: SessionRecord{
		Principal:          Principal{UserID: 7, SessionID: fixedSessionToken, ExpiresAt: now.Add(time.Hour)},
		Active:             true,
		SessionAuthVersion: 1,
		AccountAuthVersion: 1,
		ObservedAt:         now,
	}}
	service := NewService(store, time.Hour)
	if _, err := service.Authenticate(context.Background(), "urn:uuid:"+fixedSessionToken); err != nil {
		t.Fatal(err)
	}
	if store.foundToken != fixedSessionToken {
		t.Fatalf("repository token=%q", store.foundToken)
	}
}
