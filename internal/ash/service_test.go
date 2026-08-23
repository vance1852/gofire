package ash

import (
	"context"
	"testing"
	"time"
)

func TestStabilizationService(t *testing.T) {
	s := StabilizationService{Clock: func() time.Time { return time.Unix(1, 0) }}
	lot, err := s.Begin(context.Background(), Lot{ID: 1, Status: Created})
	if err != nil {
		t.Fatal(err)
	}
	lot, err = s.Complete(context.Background(), lot, true)
	if err != nil || lot.Status != Released {
		t.Fatalf("%#v %v", lot, err)
	}
	cert, err := s.Certificate(context.Background(), lot, "dest", "permit")
	if err != nil || cert.LotID != 1 {
		t.Fatalf("%#v %v", cert, err)
	}
}
