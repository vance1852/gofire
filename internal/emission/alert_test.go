package emission

import (
	"testing"
	"time"
)

func TestAlertLifecycle(t *testing.T) {
	now := time.Now()
	a := OpenAlert(1, "dioxin", Exceeded, now)
	if a.Level != "critical" || !a.Open() {
		t.Fatal("alert not open")
	}
	a = a.Acknowledge(2)
	if a.AcknowledgedBy == nil {
		t.Fatal("not acknowledged")
	}
	a, err := a.Close(now.Add(time.Minute))
	if err != nil || a.Open() {
		t.Fatalf("%#v %v", a, err)
	}
}
func TestAlertValidation(t *testing.T) {
	if (Alert{ID: 1, Pollutant: "x", Level: "bad"}).Validate() == nil {
		t.Fatal("bad alert accepted")
	}
}
