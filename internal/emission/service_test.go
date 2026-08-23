package emission

import (
	"context"
	"testing"
)

func TestMonitorService(t *testing.T) {
	s := MonitorService{Limits: map[string]float64{"NOx": 100}}
	if v, err := s.Record(context.Background(), "NOx", "mg/Nm3", 101); err != nil || v != Exceeded {
		t.Fatalf("%v %v", v, err)
	}
	if _, err := s.Record(context.Background(), "SO2", "mg/Nm3", 1); err == nil {
		t.Fatal("missing limit accepted")
	}
}
