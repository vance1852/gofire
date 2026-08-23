package intake

import (
	"context"
	"testing"
	"time"
)

func TestIntakeServiceSchedule(t *testing.T) {
	now := time.Now()
	s := IntakeService{Contracts: map[int64]Contract{1: {PlantID: 1, Supplier: "s", PermitNo: "p", MaxDailyKG: 100, Active: true}}, Slots: []Slot{{Start: now, End: now.Add(time.Hour), CapacityKG: 100}}, Clock: func() time.Time { return now }}
	if err := s.Schedule(context.Background(), 1, DeliveryInput{ExternalRef: "x", DeclaredKG: 60, ArrivalWindowStart: now, ArrivalWindowEnd: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if s.Capacity(now) != 40 {
		t.Fatalf("capacity %v", s.Capacity(now))
	}
	if err := s.Cancel(context.Background(), now, 20); err != nil || s.Capacity(now) != 60 {
		t.Fatal(err)
	}
}
func TestIntakeServiceContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := IntakeService{}
	if err := s.Cancel(ctx, time.Now(), 1); err == nil {
		t.Fatal("expected cancellation")
	}
}
