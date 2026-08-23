package auth

import (
	"fmt"
	"time"
)

type Session struct {
	ID        string
	UserID    int64
	ExpiresAt time.Time
	RevokedAt *time.Time
}

func (s Session) Valid(now time.Time) bool {
	return s.ID != "" && s.UserID > 0 && s.RevokedAt == nil && now.Before(s.ExpiresAt)
}
func (s Session) Revoke(now time.Time) (Session, error) {
	if !s.Valid(now) {
		return s, fmt.Errorf("session is not active")
	}
	s.RevokedAt = &now
	return s, nil
}
func (s Session) Remaining(now time.Time) time.Duration {
	if !s.Valid(now) {
		return 0
	}
	return s.ExpiresAt.Sub(now)
}
