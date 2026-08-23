package emission

import (
	"testing"
	"time"
)

func TestStaleSensorCannotRecord(t *testing.T) {
	now := time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
	sensor := Sensor{ID: "stack-nox", Pollutant: "NOx", Unit: "mg/Nm3", Active: true, LastSeen: now.Add(-10 * time.Minute), ExpectedInterval: time.Minute}
	if sensor.Online(now) {
		t.Fatal("stale sensor remained online")
	}
}
