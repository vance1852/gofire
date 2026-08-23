package emission

import "testing"

func TestBaseline(t *testing.T) {
	b := Baseline{Pollutant: "NOx", Value: 100, Unit: "mg/Nm3"}
	if b.Validate() != nil || b.Delta(110) != 10 || !b.Exceeded(111, 10) {
		t.Fatal("baseline failed")
	}
}
