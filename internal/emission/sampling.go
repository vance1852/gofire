package emission

import (
	"fmt"
	"time"
)

type SamplingPlan struct {
	Pollutants []string
	Interval   time.Duration
	Next       time.Time
}

func (p SamplingPlan) Validate() error {
	if len(p.Pollutants) == 0 || p.Interval <= 0 || p.Next.IsZero() {
		return fmt.Errorf("sampling plan invalid")
	}
	return nil
}
func (p SamplingPlan) Due(now time.Time) bool { return !now.Before(p.Next) }
func (p SamplingPlan) Advance() SamplingPlan  { p.Next = p.Next.Add(p.Interval); return p }
