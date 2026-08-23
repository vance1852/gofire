package ash

import "fmt"

type AshPolicy struct {
	RequireQuality, RequireCertificate bool
	MaxMoisture                        float64
}

func (p AshPolicy) Validate() error {
	if p.MaxMoisture < 0 || p.MaxMoisture > 100 {
		return fmt.Errorf("ash policy invalid")
	}
	return nil
}
func (p AshPolicy) Allows(quality, certificate bool, moisture float64) bool {
	return p.Validate() == nil && moisture <= p.MaxMoisture && (!p.RequireQuality || quality) && (!p.RequireCertificate || certificate)
}
func (p AshPolicy) MoistureLimit() float64 { return p.MaxMoisture }
