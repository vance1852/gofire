package emission

import (
	"testing"
	"time"
)

func TestCalibration(t *testing.T) {
	now := time.Now()
	c := Calibration{SensorID: "s", Scale: 2, PerformedAt: now, PerformedBy: 1}
	if c.Validate() != nil || c.Apply(3) != 6 || !CalibrationDue(c, now.Add(time.Hour), time.Minute) {
		t.Fatal("calibration mismatch")
	}
}
