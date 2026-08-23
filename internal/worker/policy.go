package worker

import (
	"fmt"
	"time"
)

type Policy struct {
	MaxAttempts         int
	BaseDelay, MaxDelay time.Duration
}

func (p Policy) Validate() error {
	if p.MaxAttempts < 1 || p.BaseDelay <= 0 || p.MaxDelay < p.BaseDelay {
		return fmt.Errorf("worker policy is invalid")
	}
	return nil
}
func (p Policy) Next(attempt int, now time.Time) time.Time {
	return now.Add(Backoff(attempt, p.BaseDelay, p.MaxDelay))
}
func (p Policy) Terminal(attempt int) bool { return !Retryable(attempt, p.MaxAttempts) }
