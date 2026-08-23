package burn

import (
	"fmt"
	"time"
)

type HeatPoint struct {
	At                            time.Time
	Temperature, Oxygen, Pressure float64
}

func ValidateHeatPoint(p HeatPoint) error {
	if p.At.IsZero() {
		return fmt.Errorf("heat timestamp required")
	}
	if p.Temperature < 0 || p.Oxygen < 0 || p.Pressure < 0 {
		return fmt.Errorf("heat values cannot be negative")
	}
	return nil
}
func PeakTemperature(points []HeatPoint) float64 {
	peak := 0.0
	for _, p := range points {
		if p.Temperature > peak {
			peak = p.Temperature
		}
	}
	return peak
}
func PressureStable(points []HeatPoint, low, high float64) bool {
	if len(points) == 0 {
		return false
	}
	for _, p := range points {
		if p.Pressure < low || p.Pressure > high {
			return false
		}
	}
	return true
}
func CoolingReady(points []HeatPoint, threshold float64) bool {
	return len(points) > 0 && points[len(points)-1].Temperature <= threshold
}
func DurationAbove(points []HeatPoint, threshold float64) time.Duration {
	if len(points) < 2 {
		return 0
	}
	var total time.Duration
	for i := 1; i < len(points); i++ {
		if points[i-1].Temperature > threshold {
			total += points[i].At.Sub(points[i-1].At)
		}
	}
	return total
}
