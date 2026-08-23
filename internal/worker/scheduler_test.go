package worker

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestBackoff(t *testing.T) {
	if Backoff(0, time.Second, time.Minute) != time.Second || Backoff(10, time.Second, time.Minute) != time.Minute || !Retryable(2, 3) || Retryable(3, 3) {
		t.Fatal("backoff mismatch")
	}
}
func TestSchedulerStops(t *testing.T) {
	var count atomic.Int32
	s := &Scheduler{}
	s.Add(Schedule{Name: "x", Every: time.Millisecond, Run: func(context.Context) error { count.Add(1); return nil }})
	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx)
	time.Sleep(5 * time.Millisecond)
	cancel()
	s.Stop()
	if count.Load() == 0 {
		t.Fatal("scheduler did not run")
	}
}
func TestGroupStop(t *testing.T) {
	ctx, g := NewGroup(context.Background())
	g.Stop()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("group not cancelled")
	}
}
