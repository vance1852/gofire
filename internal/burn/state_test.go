package burn

import (
	"testing"
	"time"
)

func TestAdvanceRejectsSkippingState(t *testing.T) {
	_, err := Advance(Batch{Status: Queued}, Burning, time.Now())
	if err == nil {
		t.Fatal("expected invalid transition")
	}
}
func TestAdvanceCompletesBatch(t *testing.T) {
	b := Batch{Status: Queued}
	for _, next := range []Status{Feeding, Burning, Cooling, Completed} {
		var err error
		b, err = Advance(b, next, time.Now())
		if err != nil {
			t.Fatal(err)
		}
	}
	if b.CompletedAt == nil || b.Status != Completed {
		t.Fatalf("batch not completed: %#v", b)
	}
}
