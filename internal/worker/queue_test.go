package worker

import (
	"testing"
	"time"
)

func TestQueueStats(t *testing.T) {
	q := QueueStats{Queued: 2, Leased: 1, Succeeded: 3}
	if q.Validate() != nil || q.Pending() != 3 || !q.Healthy() {
		t.Fatal("queue stats failed")
	}
	if (QueueStats{Queued: -1}).Validate() == nil {
		t.Fatal("invalid stats accepted")
	}
}
func TestHeartbeat(t *testing.T) {
	h := Heartbeat{WorkerID: "w", At: nowForTest(), Lease: time.Minute}
	if !h.Alive(nowForTest().Add(time.Second)) || !h.Expired(nowForTest().Add(2*time.Minute)) {
		t.Fatal("heartbeat failed")
	}
}
