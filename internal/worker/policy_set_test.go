package worker

import "testing"

func TestWorkerPolicy(t *testing.T) {
	p := WorkerPolicy{MaxAttempts: 3, MaxConcurrent: 2, LeaseSeconds: 30}
	if p.Validate() != nil || !p.CanStart(1) || p.CanStart(2) {
		t.Fatal("worker policy failed")
	}
}
