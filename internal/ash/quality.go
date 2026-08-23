package ash

import (
	"fmt"
	"math"
)

type Quality struct{ Chloride, Moisture, HeavyMetal float64 }

func (q Quality) Validate() error {
	if q.Chloride < 0 || q.Moisture < 0 || q.HeavyMetal < 0 || math.IsNaN(q.Chloride) {
		return fmt.Errorf("quality values must be non-negative")
	}
	if q.Moisture > 100 {
		return fmt.Errorf("moisture cannot exceed 100 percent")
	}
	return nil
}
func (q Quality) Hazardous() bool { return q.HeavyMetal > 50 || q.Chloride > 5 }
func (q Quality) ReleaseAllowed() bool {
	return q.Validate() == nil && !q.Hazardous() && q.Moisture <= 20
}
func Blend(a, b Quality, kgA, kgB float64) (Quality, error) {
	if kgA < 0 || kgB < 0 || kgA+kgB == 0 {
		return Quality{}, fmt.Errorf("blend quantities invalid")
	}
	if err := a.Validate(); err != nil {
		return Quality{}, err
	}
	if err := b.Validate(); err != nil {
		return Quality{}, err
	}
	total := kgA + kgB
	return Quality{Chloride: (a.Chloride*kgA + b.Chloride*kgB) / total, Moisture: (a.Moisture*kgA + b.Moisture*kgB) / total, HeavyMetal: (a.HeavyMetal*kgA + b.HeavyMetal*kgB) / total}, nil
}
