package burn

import "fmt"

type BurnPolicy struct {
	MinTemperature, MaxTemperature float64
	RequireChecklist               bool
	MaxBatchMinutes                int
}

func (p BurnPolicy) Validate() error {
	if p.MinTemperature < 0 || p.MaxTemperature <= p.MinTemperature || p.MaxBatchMinutes < 1 {
		return fmt.Errorf("burn policy invalid")
	}
	return nil
}
func (p BurnPolicy) Within(t float64) bool {
	return p.Validate() == nil && t >= p.MinTemperature && t <= p.MaxTemperature
}
func (p BurnPolicy) Deadline(start int64) int64 { return start + int64(p.MaxBatchMinutes)*60 }
