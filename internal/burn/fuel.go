package burn

import "fmt"

type FuelMix struct{ WasteKG, AuxiliaryKG float64 }

func (f FuelMix) Validate() error {
	if f.WasteKG <= 0 || f.AuxiliaryKG < 0 {
		return fmt.Errorf("fuel mix invalid")
	}
	return nil
}
func (f FuelMix) AuxiliaryRatio() float64 {
	total := f.WasteKG + f.AuxiliaryKG
	if total == 0 {
		return 0
	}
	return f.AuxiliaryKG / total
}
func (f FuelMix) WithinLimit(max float64) bool {
	return f.Validate() == nil && f.AuxiliaryRatio() <= max
}
