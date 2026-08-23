package intake

import "fmt"

type AcceptanceLimits struct{ MinKG, MaxKG, MaxMoisture float64 }

func (l AcceptanceLimits) Validate() error {
	if l.MinKG <= 0 || l.MaxKG < l.MinKG || l.MaxMoisture < 0 || l.MaxMoisture > 100 {
		return fmt.Errorf("acceptance limits invalid")
	}
	return nil
}
func (l AcceptanceLimits) Accept(kg, moisture float64) bool {
	return l.Validate() == nil && kg >= l.MinKG && kg <= l.MaxKG && moisture <= l.MaxMoisture
}
func (l AcceptanceLimits) Clamp(kg float64) float64 {
	if kg < l.MinKG {
		return l.MinKG
	}
	if kg > l.MaxKG {
		return l.MaxKG
	}
	return kg
}
