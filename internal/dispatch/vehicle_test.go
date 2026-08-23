package dispatch

import "testing"

func TestVehicle(t *testing.T) {
	v, err := SelectVehicle([]Vehicle{{Plate: "A", CapacityKG: 100, Available: true, Driver: "d"}}, 50)
	if err != nil {
		t.Fatal(err)
	}
	v, err = ReserveVehicle(v)
	if err != nil || v.Available {
		t.Fatal("reserve failed")
	}
	v = ReleaseVehicle(v)
	if !v.Available {
		t.Fatal("release failed")
	}
}
