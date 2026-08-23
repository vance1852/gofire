package dispatch

import (
	"testing"
	"time"
)

func TestTrackingRejectsLateEvent(t *testing.T) {
	base := time.Date(2026, 8, 23, 8, 0, 0, 0, time.UTC)
	chain := []Checkpoint{{Location: "gate", SignedBy: "operator", ArrivedAt: base.Add(20 * time.Minute)}}
	if _, err := AppendCheckpoint(chain, Checkpoint{Location: "weighbridge", SignedBy: "operator", ArrivedAt: base.Add(10 * time.Minute)}); err == nil {
		t.Fatal("expected late checkpoint to be rejected")
	}
}
