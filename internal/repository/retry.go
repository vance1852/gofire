package repository

import "time"

type RetryState struct {
	Attempts  int
	NextAt    time.Time
	LastError string
}

func (r RetryState) Ready(now time.Time) bool { return r.Attempts > 0 && !now.Before(r.NextAt) }
func (r RetryState) Permanent(max int) bool   { return r.Attempts >= max }
func (r RetryState) Schedule(now time.Time, delay time.Duration) RetryState {
	r.Attempts++
	r.NextAt = now.Add(delay)
	return r
}
