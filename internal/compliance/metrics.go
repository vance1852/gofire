package compliance

import (
	"fmt"
	"sort"
	"time"
)

type Metric struct {
	Name          string
	Value, Target float64
	Unit          string
	At            time.Time
}

func (m Metric) Pass() bool { return m.Value <= m.Target }
func ValidateMetric(m Metric) error {
	if m.Name == "" || m.Unit == "" || m.At.IsZero() {
		return fmt.Errorf("metric identity is incomplete")
	}
	if m.Value < 0 || m.Target <= 0 {
		return fmt.Errorf("metric values invalid")
	}
	return nil
}
func Rank(metrics []Metric) []Metric {
	out := append([]Metric(nil), metrics...)
	sort.Slice(out, func(i, j int) bool { return out[i].Value/out[i].Target > out[j].Value/out[j].Target })
	return out
}
func ComplianceRate(metrics []Metric) float64 {
	if len(metrics) == 0 {
		return 1
	}
	passed := 0
	for _, m := range metrics {
		if m.Pass() {
			passed++
		}
	}
	return float64(passed) / float64(len(metrics))
}
func Threshold(value, target float64) string {
	if target <= 0 {
		return "invalid"
	}
	ratio := value / target
	if ratio <= 1 {
		return "normal"
	}
	if ratio <= 1.1 {
		return "watch"
	}
	return "breach"
}
