package compliance

import "fmt"

type ThresholdSet struct{ Warning, Critical float64 }

func (t ThresholdSet) Validate() error {
	if t.Warning < 0 || t.Critical <= t.Warning {
		return fmt.Errorf("thresholds invalid")
	}
	return nil
}
func (t ThresholdSet) Level(value float64) string {
	if value >= t.Critical {
		return "critical"
	}
	if value >= t.Warning {
		return "warning"
	}
	return "normal"
}
