package burn

import (
	"fmt"
	"math"
	"time"
)

type Parameters struct {
	TemperatureC, OxygenPercent, FeedRateKGMin float64
	SampledAt                                  time.Time
}

func (p Parameters) Validate() error {
	if p.TemperatureC < 700 || p.TemperatureC > 1300 {
		return fmt.Errorf("temperature outside operating range")
	}
	if p.OxygenPercent < 3 || p.OxygenPercent > 18 {
		return fmt.Errorf("oxygen outside operating range")
	}
	if p.FeedRateKGMin <= 0 || math.IsNaN(p.FeedRateKGMin) {
		return fmt.Errorf("feed rate is invalid")
	}
	if p.SampledAt.IsZero() {
		return fmt.Errorf("sample time is required")
	}
	return nil
}
func (p Parameters) Stable() bool {
	return p.TemperatureC >= 850 && p.OxygenPercent >= 6 && p.OxygenPercent <= 12
}
func Average(values []Parameters) (Parameters, error) {
	if len(values) == 0 {
		return Parameters{}, fmt.Errorf("no parameters")
	}
	var out Parameters
	for _, v := range values {
		out.TemperatureC += v.TemperatureC
		out.OxygenPercent += v.OxygenPercent
		out.FeedRateKGMin += v.FeedRateKGMin
	}
	n := float64(len(values))
	out.TemperatureC /= n
	out.OxygenPercent /= n
	out.FeedRateKGMin /= n
	out.SampledAt = values[len(values)-1].SampledAt
	return out, nil
}
func WithinWindow(p Parameters, start, end time.Time) bool {
	return !p.SampledAt.Before(start) && !p.SampledAt.After(end)
}
