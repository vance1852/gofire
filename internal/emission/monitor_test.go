package emission

import (
	"testing"
	"time"
)

func TestGroupIncidents(t *testing.T) {
	now := time.Now()
	items := []Reading{{Pollutant: "NOx", Value: 120, At: now.Add(2 * time.Minute)}, {Pollutant: "NOx", Value: 110, At: now}, {Pollutant: "SO2", Value: 5, At: now}}
	got := GroupIncidents(items, map[string]float64{"NOx": 100, "SO2": 10})
	if len(got) != 1 || got[0].Count != 2 || got[0].Peak != 120 {
		t.Fatalf("%#v", got)
	}
}
func TestMonitorUnits(t *testing.T) {
	for _, tc := range []struct {
		p, u string
		ok   bool
	}{{"NOx", "mg/Nm3", true}, {"SO2", "mg/Nm3", true}, {"NOx", "ppm", false}, {"unknown", "mg/Nm3", false}, {"unknown", "", false}} {
		if (ValidateUnit(tc.p, tc.u) == nil) != tc.ok {
			t.Fatalf("%s %s", tc.p, tc.u)
		}
	}
}
func TestIncidentDuration(t *testing.T) {
	now := time.Now()
	if Duration(Incident{FirstAt: now, LastAt: now.Add(time.Hour)}) != time.Hour {
		t.Fatal("duration mismatch")
	}
}
