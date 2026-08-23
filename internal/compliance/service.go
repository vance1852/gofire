package compliance

import (
	"context"
	"fmt"
	"time"
)

type ComplianceService struct {
	Permits  []Permit
	Location *time.Location
	Clock    func() time.Time
}

func (s ComplianceService) Permit(ctx context.Context, number, pollutant string) (Permit, error) {
	if err := ctx.Err(); err != nil {
		return Permit{}, err
	}
	now := s.now()
	for _, p := range s.Permits {
		if p.Number == number && p.Covers(pollutant) {
			if err := p.Validate(now); err != nil {
				return Permit{}, err
			}
			return p, nil
		}
	}
	return Permit{}, fmt.Errorf("permit does not cover pollutant")
}
func (s ComplianceService) Day(ctx context.Context, at time.Time) (Window, error) {
	if err := ctx.Err(); err != nil {
		return Window{}, err
	}
	return BuildWindow(s.Location, at)
}
func (s ComplianceService) Status(exceeded int) string { return Classify(exceeded) }
func (s ComplianceService) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}
