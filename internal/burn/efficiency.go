package burn

import "fmt"

type Efficiency struct{ InputKG, EnergyKWh, AuxiliaryKWh float64 }

func (e Efficiency) Validate() error {
	if e.InputKG <= 0 || e.EnergyKWh < 0 || e.AuxiliaryKWh < 0 {
		return fmt.Errorf("efficiency values invalid")
	}
	return nil
}
func (e Efficiency) NetEnergy() float64 { return e.EnergyKWh - e.AuxiliaryKWh }
func (e Efficiency) KWhPerKG() float64 {
	if e.InputKG <= 0 {
		return 0
	}
	return e.NetEnergy() / e.InputKG
}
func (e Efficiency) Positive() bool { return e.Validate() == nil && e.NetEnergy() > 0 }
