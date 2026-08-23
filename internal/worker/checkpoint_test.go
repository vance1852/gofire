package worker

import (
	"testing"
	"time"
)

func TestCheckpoint(t *testing.T) {
	var c Checkpoint
	now := time.Now()
	if c.Mark(now) != nil || c.Mark(now.Add(-time.Second)) == nil {
		t.Fatal("checkpoint ordering failed")
	}
	last, count := c.Snapshot()
	if !last.Equal(now) || count != 1 {
		t.Fatal("snapshot mismatch")
	}
}
