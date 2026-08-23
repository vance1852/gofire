package burn

import (
	"testing"
	"time"
)

func TestRecovery(t *testing.T) {
	now := time.Now()
	b, record, err := RecoverBatch(Batch{ID: 1, Status: Aborted, Version: 2}, RecoverResume, 1, now)
	if err != nil || b.Status != Queued || record.Action != RecoverResume {
		t.Fatalf("%#v %#v %v", b, record, err)
	}
	if !RecoveryOverdue(now, now.Add(time.Hour)) {
		t.Fatal("deadline not exceeded")
	}
}
