package worker

import "time"

type Heartbeat struct {
	WorkerID string
	At       time.Time
	Lease    time.Duration
}

func (h Heartbeat) Alive(now time.Time) bool {
	return h.WorkerID != "" && !h.At.IsZero() && now.Sub(h.At) <= h.Lease
}
func (h Heartbeat) Expired(now time.Time) bool { return !h.Alive(now) }
