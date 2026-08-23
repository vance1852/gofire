package auth

import (
	"testing"
	"time"
)

func TestSession(t *testing.T) {
	now := time.Now()
	s := Session{ID: "x", UserID: 1, ExpiresAt: now.Add(time.Hour)}
	if !s.Valid(now) || s.Remaining(now) != time.Hour {
		t.Fatal("session invalid")
	}
	s, err := s.Revoke(now)
	if err != nil || s.Valid(now) {
		t.Fatal("revoke failed")
	}
	if _, err := s.Revoke(now); err == nil {
		t.Fatal("double revoke accepted")
	}
}
