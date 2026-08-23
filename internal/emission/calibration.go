package emission

import (
	"fmt"
	"math"
	"time"
)

type Calibration struct {
	SensorID      string
	Offset, Scale float64
	PerformedAt   time.Time
	PerformedBy   int64
}

func (c Calibration) Validate() error {
	if c.SensorID == "" || c.PerformedBy <= 0 || c.PerformedAt.IsZero() {
		return fmt.Errorf("calibration identity incomplete")
	}
	if c.Scale == 0 || math.IsNaN(c.Scale) || math.IsInf(c.Scale, 0) {
		return fmt.Errorf("calibration scale invalid")
	}
	return nil
}
func (c Calibration) Apply(raw float64) float64 { return (raw + c.Offset) * c.Scale }
func CalibrationDue(c Calibration, now time.Time, interval time.Duration) bool {
	return now.After(c.PerformedAt.Add(interval))
}
func CalibrationDrift(before, after Calibration) float64 { return after.Scale - before.Scale }
