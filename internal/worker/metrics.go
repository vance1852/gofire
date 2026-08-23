package worker

import (
	"sync/atomic"
	"time"
)

type Metrics struct {
	Claimed, Completed, Failed atomic.Int64
	LastRun                    atomic.Int64
}

func (m *Metrics) MarkClaimed()   { m.Claimed.Add(1); m.LastRun.Store(time.Now().UnixNano()) }
func (m *Metrics) MarkCompleted() { m.Completed.Add(1) }
func (m *Metrics) MarkFailed()    { m.Failed.Add(1) }
func (m *Metrics) Snapshot() (int64, int64, int64, time.Time) {
	return m.Claimed.Load(), m.Completed.Load(), m.Failed.Load(), time.Unix(0, m.LastRun.Load())
}
