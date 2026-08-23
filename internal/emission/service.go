package emission

import (
	"context"
	"fmt"
	"time"
)

type MonitorService struct {
	Limits map[string]float64
	Clock  func() time.Time
}

func (s MonitorService) Record(ctx context.Context, pollutant, unit string, value float64) (Verdict, error) {
	if err := ctx.Err(); err != nil {
		return Pending, err
	}
	if err := ValidateUnit(pollutant, unit); err != nil {
		return Pending, err
	}
	limit, ok := s.Limits[pollutant]
	if !ok {
		return Pending, fmt.Errorf("limit not configured")
	}
	return Evaluate(Sample{Pollutant: pollutant, Unit: unit, Value: value, Limit: limit})
}
func (s MonitorService) Scan(ctx context.Context, readings []Reading) []Incident {
	if ctx.Err() != nil {
		return nil
	}
	limits := s.Limits
	return GroupIncidents(append([]Reading(nil), readings...), limits)
}
func (s MonitorService) At() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}
