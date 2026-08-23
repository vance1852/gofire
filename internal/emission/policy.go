package emission

import "fmt"

type EmissionPolicy struct {
	RequireCalibration bool
	MaxGapMinutes      int
	AllowEstimated     bool
}

func (p EmissionPolicy) Validate() error {
	if p.MaxGapMinutes < 1 {
		return fmt.Errorf("emission policy invalid")
	}
	return nil
}
func (p EmissionPolicy) Accepts(calibrated, estimated bool) bool {
	return p.Validate() == nil && (!p.RequireCalibration || calibrated) && (p.AllowEstimated || !estimated)
}
func (p EmissionPolicy) MaxGapSeconds() int { return p.MaxGapMinutes * 60 }
