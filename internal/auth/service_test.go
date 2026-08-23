package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vance1852/gofire/internal/platform"
)

const fixedSessionToken = "de48e13b-04bf-4c69-843a-f7a585086bc6"

type contextMarkerKey struct{}

type fakeStore struct {
	account       AccountRecord
	accountErr    error
	session       SessionRecord
	sessionErr    error
	createErr     error
	revokeErr     error
	revokeResult  bool
	createdToken  string
	createdUserID int64
	createdExpiry time.Time
	revokedToken  string
	revokedUserID int64
	revokedAt     time.Time
	contextMarker string
}

func (s *fakeStore) captureContext(ctx context.Context) {
	if marker, ok := ctx.Value(contextMarkerKey{}).(string); ok {
		s.contextMarker = marker
	}
}

func (s *fakeStore) FindAccountByUsername(ctx context.Context, _ string) (AccountRecord, error) {
	s.captureContext(ctx)
	return s.account, s.accountErr
}

func (s *fakeStore) CreateSession(ctx context.Context, token string, userID int64, expiresAt time.Time) error {
	s.captureContext(ctx)
	s.createdToken = token
	s.createdUserID = userID
	s.createdExpiry = expiresAt
	return s.createErr
}

func (s *fakeStore) FindSession(ctx context.Context, _ string) (SessionRecord, error) {
	s.captureContext(ctx)
	return s.session, s.sessionErr
}

func (s *fakeStore) RevokeSession(ctx context.Context, token string, userID int64, revokedAt time.Time) (bool, error) {
	s.captureContext(ctx)
	s.revokedToken = token
	s.revokedUserID = userID
	s.revokedAt = revokedAt
	return s.revokeResult, s.revokeErr
}

func TestServiceLoginPersistsFixedExpiryAndPropagatesContext(t *testing.T) {
	now := time.Date(2031, time.January, 3, 10, 0, 0, 0, time.UTC)
	hash, err := HashPassword("a-strong-password")
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeStore{account: AccountRecord{
		Principal:    Principal{UserID: 7, PlantID: 4, Username: "operator", Role: RoleOperator},
		PasswordHash: hash,
		Active:       true,
	}}
	service := NewService(store, 90*time.Minute, platform.FixedClock{Value: now})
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
	if store.createdToken != fixedSessionToken || store.createdUserID != 7 || !store.createdExpiry.Equal(wantExpiry) {
		t.Fatalf("unexpected persisted session token=%q user=%d expiry=%s", store.createdToken, store.createdUserID, store.createdExpiry)
	}
	if store.contextMarker != "http-request" {
		t.Fatalf("request context was not propagated: %q", store.contextMarker)
	}
}

func TestServiceLoginRejectsWrongPasswordWithoutCreatingSession(t *testing.T) {
	hash, err := HashPassword("a-strong-password")
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeStore{account: AccountRecord{PasswordHash: hash, Active: true}}
	service := NewService(store, time.Hour, platform.FixedClock{Value: time.Date(2031, time.January, 3, 10, 0, 0, 0, time.UTC)})
	if _, err := service.Login(context.Background(), "operator", "incorrect-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("error=%v", err)
	}
	if store.createdToken != "" {
		t.Fatal("session was created for invalid credentials")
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
		{name: "valid", session: SessionRecord{Principal: Principal{UserID: 1, SessionID: fixedSessionToken, ExpiresAt: now.Add(time.Minute)}, Active: true}},
		{name: "expired at boundary", session: SessionRecord{Principal: Principal{UserID: 1, SessionID: fixedSessionToken, ExpiresAt: now}, Active: true}, wantErr: ErrSessionExpired},
		{name: "revoked", session: SessionRecord{Principal: Principal{UserID: 1, SessionID: fixedSessionToken, ExpiresAt: now.Add(time.Minute)}, RevokedAt: &revokedAt, Active: true}, wantErr: ErrSessionRevoked},
		{name: "inactive", session: SessionRecord{Principal: Principal{UserID: 1, SessionID: fixedSessionToken, ExpiresAt: now.Add(time.Minute)}}, wantErr: ErrAccountInactive},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &fakeStore{session: test.session}
			service := NewService(store, time.Hour, platform.FixedClock{Value: now})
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
			Principal: Principal{UserID: 7, SessionID: fixedSessionToken, ExpiresAt: now.Add(time.Hour)},
			RevokedAt: &revokedAt,
			Active:    true,
		},
	}
	service := NewService(store, time.Hour, platform.FixedClock{Value: now})
	principal := Principal{UserID: 7, SessionID: fixedSessionToken}
	if err := service.Logout(context.Background(), principal); !errors.Is(err, ErrSessionRevoked) {
		t.Fatalf("zero-row logout error=%v", err)
	}
	if store.revokedToken != fixedSessionToken || store.revokedUserID != 7 || !store.revokedAt.Equal(now) {
		t.Fatalf("unexpected revocation target token=%q user=%d at=%s", store.revokedToken, store.revokedUserID, store.revokedAt)
	}
}
