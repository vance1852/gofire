package repository

import (
	"testing"
	"time"
)

func TestRetryState(t *testing.T) {
	now := time.Now()
	r := RetryState{}.Schedule(now, time.Minute)
	if !r.Ready(now.Add(time.Minute)) || r.Permanent(1) == false {
		t.Fatal("retry state failed")
	}
}
func TestTransactionLog(t *testing.T) {
	l := TransactionLog{ID: 1, Operation: "x", Started: now(), Finished: now().Add(time.Second), Committed: true}
	if l.Validate() != nil || l.Duration() != time.Second {
		t.Fatal("transaction log failed")
	}
}
func now() time.Time { return time.Unix(0, 0) }
