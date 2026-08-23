package auth

import (
	"testing"
	"time"
)

func TestRevokedSessionRejected(t *testing.T) {
	now := time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
	session := Session{ID: "session-1", UserID: 42, ExpiresAt: now.Add(time.Hour)}
	revoked, err := session.Revoke(now)
	if err != nil {
		t.Fatal(err)
	}
	if revoked.Valid(now) {
		t.Fatal("revoked session remained valid")
	}
}
