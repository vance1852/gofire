package burn

import "testing"

func TestEfficiency(t *testing.T) {
	e := Efficiency{InputKG: 100, EnergyKWh: 500, AuxiliaryKWh: 100}
	if e.Validate() != nil || e.NetEnergy() != 400 || e.KWhPerKG() != 4 || !e.Positive() {
		t.Fatal("efficiency failed")
	}
}
