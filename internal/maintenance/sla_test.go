package maintenance

import (
	"testing"
	"time"
)

func TestDefaultSLA(t *testing.T) {
	if DefaultSLA("critical").Response != 15*time.Minute || DefaultSLA("high").Restore != 12*time.Hour || DefaultSLA("normal").Response != 4*time.Hour {
		t.Fatal("wrong SLA")
	}
}
func TestCheckDeadline(t *testing.T) {
	now := time.Now()
	if CheckDeadline(now.Add(-time.Hour), now, DefaultSLA("critical")) != nil {
		t.Fatal("deadline should pass")
	}
	if CheckDeadline(now.Add(-10*time.Hour), now, DefaultSLA("critical")) == nil {
		t.Fatal("deadline should fail")
	}
}
func TestEscalate(t *testing.T) {
	w, err := Escalate(WorkOrder{Status: Open}, time.Now(), DefaultSLA("normal"))
	if err != nil || w.Status != Assigned {
		t.Fatalf("%#v %v", w, err)
	}
}
