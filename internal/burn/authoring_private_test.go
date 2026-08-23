package burn

import (
	"testing"
	"time"
)

func TestBatchTransitionRejectsSkip(t *testing.T) {
	if _, err := Advance(Batch{Status: Queued}, Burning, time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("queued batch skipped feeding")
	}
}
