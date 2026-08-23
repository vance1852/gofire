package emission

import (
	"context"
	"errors"
	"testing"
)

func TestMonitorService(t *testing.T) {
	s := MonitorService{Limits: map[string]float64{"NOx": 100}}
	if v, err := s.Record(context.Background(), "NOx", "mg/Nm3", 101); err != nil || v != Exceeded {
		t.Fatalf("%v %v", v, err)
	}
	if _, err := s.Record(context.Background(), "SO2", "mg/Nm3", 1); !errors.Is(err, ErrLimitNotConfigured) {
		t.Fatal("missing limit accepted")
	}
	if _, err := s.Record(context.Background(), "NOx", "ppm", 1); !errors.Is(err, ErrInvalidUnit) {
		t.Fatalf("invalid unit error = %v", err)
	}
}
