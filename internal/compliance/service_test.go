package compliance

import (
	"context"
	"testing"
	"time"
)

func TestComplianceService(t *testing.T) {
	now := time.Now()
	s := ComplianceService{Permits: []Permit{{Number: "P", Pollutants: []string{"NOx"}, Issued: now.Add(-time.Hour), Expires: now.Add(time.Hour), Active: true}}, Location: time.FixedZone("test", 8*3600), Clock: func() time.Time { return now }}
	if _, err := s.Permit(context.Background(), "P", "NOx"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Permit(context.Background(), "P", "SO2"); err == nil {
		t.Fatal("uncovered pollutant accepted")
	}
	if w, err := s.Day(context.Background(), now); err != nil || w.End.Sub(w.Start) != 24*time.Hour {
		t.Fatalf("%#v %v", w, err)
	}
}
