package emission

import (
	"testing"
	"time"
)

func TestSensors(t *testing.T) {
	now := time.Now()
	s := Sensor{ID: "s", Pollutant: "NOx", Unit: "mg/Nm3", Active: true, LastSeen: now, ExpectedInterval: time.Minute}
	if s.Validate() != nil || !s.Online(now) {
		t.Fatal("sensor invalid")
	}
	sensors := SensorStale([]Sensor{s, {ID: "old", Pollutant: "SO2", Unit: "mg/Nm3", Active: true, LastSeen: now.Add(-time.Hour), ExpectedInterval: time.Minute}}, now)
	if len(sensors) != 1 {
		t.Fatal("stale filter mismatch")
	}
}
