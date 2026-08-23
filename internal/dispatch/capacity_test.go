package dispatch

import "testing"

func TestFleetCapacity(t *testing.T) {
	c := FleetCapacity{Vehicles: 2, AvailableKG: 100}
	var err error
	c, err = c.Allocate(40)
	if err != nil || c.AvailableKG != 60 {
		t.Fatal("capacity allocation failed")
	}
	if _, err = c.Allocate(70); err == nil {
		t.Fatal("over allocation accepted")
	}
}
func TestDocuments(t *testing.T) {
	d := Document{Number: "1", Kind: "manifest", Hash: "h"}
	if d.Ready() {
		t.Fatal("unsigned document ready")
	}
	if !Sign(d).Ready() {
		t.Fatal("signed document not ready")
	}
}
