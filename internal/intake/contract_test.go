package intake

import (
	"testing"
	"time"
)

func TestContractValidation(t *testing.T) {
	cases := []struct {
		name string
		c    Contract
		ok   bool
	}{{"valid", Contract{PlantID: 1, Supplier: "A", PermitNo: "P", MaxDailyKG: 1, Active: true}, true}, {"zero plant", Contract{Supplier: "A", PermitNo: "P", MaxDailyKG: 1, Active: true}, false}, {"blank supplier", Contract{PlantID: 1, PermitNo: "P", MaxDailyKG: 1, Active: true}, false}, {"blank permit", Contract{PlantID: 1, Supplier: "A", MaxDailyKG: 1, Active: true}, false}, {"negative cap", Contract{PlantID: 1, Supplier: "A", PermitNo: "P", MaxDailyKG: -1, Active: true}, false}, {"nan cap", Contract{PlantID: 1, Supplier: "A", PermitNo: "P", MaxDailyKG: 0, Active: true}, false}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.c.Validate() == nil
			if got != tc.ok {
				t.Fatalf("got %v", got)
			}
		})
	}
}
func TestContractAccepts(t *testing.T) {
	c := Contract{PlantID: 1, Supplier: "A", PermitNo: "P", MaxDailyKG: 100, Active: true}
	now := time.Now()
	cases := []struct {
		name string
		in   DeliveryInput
		ok   bool
	}{{"valid", DeliveryInput{ExternalRef: "x", DeclaredKG: 50, ArrivalWindowStart: now, ArrivalWindowEnd: now.Add(time.Hour)}, true}, {"empty ref", DeliveryInput{DeclaredKG: 50, ArrivalWindowStart: now, ArrivalWindowEnd: now.Add(time.Hour)}, false}, {"over cap", DeliveryInput{ExternalRef: "x", DeclaredKG: 101, ArrivalWindowStart: now, ArrivalWindowEnd: now.Add(time.Hour)}, false}, {"bad window", DeliveryInput{ExternalRef: "x", DeclaredKG: 50, ArrivalWindowStart: now, ArrivalWindowEnd: now}, false}, {"inactive", DeliveryInput{ExternalRef: "x", DeclaredKG: 50, ArrivalWindowStart: now, ArrivalWindowEnd: now.Add(time.Hour)}, false}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cc := c
			if tc.name == "inactive" {
				cc.Active = false
			}
			got := cc.Accepts(tc.in) == nil
			if got != tc.ok {
				t.Fatalf("got %v", got)
			}
		})
	}
}
func TestSlotReservation(t *testing.T) {
	now := time.Now()
	slots := []Slot{{Start: now, End: now.Add(time.Hour), CapacityKG: 100}}
	updated, err := Reserve(slots, now.Add(10*time.Minute), 50)
	if err != nil || updated[0].ReservedKG != 50 {
		t.Fatalf("%#v %v", updated, err)
	}
	if _, err = Reserve(updated, now.Add(10*time.Minute), 60); err == nil {
		t.Fatal("expected capacity error")
	}
	released := Release(updated, now.Add(10*time.Minute), 20)
	if released[0].ReservedKG != 30 {
		t.Fatalf("got %v", released[0].ReservedKG)
	}
}
