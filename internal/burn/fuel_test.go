package burn

import "testing"

func TestFuelMix(t *testing.T) {
	f := FuelMix{WasteKG: 100, AuxiliaryKG: 10}
	if f.Validate() != nil || f.AuxiliaryRatio() >= .2 || !f.WithinLimit(.2) {
		t.Fatal("fuel mix failed")
	}
	if (FuelMix{}).WithinLimit(.2) {
		t.Fatal("empty fuel accepted")
	}
}
func TestChecklist(t *testing.T) {
	c := Checklist{OperatorID: 1}
	c = Mark(c, "lockout")
	c = Mark(c, "gas")
	if c.Validate([]string{"lockout", "gas"}) != nil {
		t.Fatal("checklist failed")
	}
}
