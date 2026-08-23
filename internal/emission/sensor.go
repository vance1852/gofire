package emission

import (
	"fmt"
	"time"
)

type Sensor struct {
	ID, Pollutant, Unit string
	Active              bool
	LastSeen            time.Time
	ExpectedInterval    time.Duration
}

func (s Sensor) Validate() error {
	if s.ID == "" || s.Pollutant == "" || s.Unit == "" || s.ExpectedInterval <= 0 {
		return fmt.Errorf("sensor definition invalid")
	}
	return nil
}
func (s Sensor) Online(now time.Time) bool {
	return s.Active && !s.LastSeen.IsZero() && now.Sub(s.LastSeen) <= s.ExpectedInterval*2
}
func MarkSeen(s Sensor, at time.Time) (Sensor, error) {
	if at.IsZero() {
		return s, fmt.Errorf("sensor time required")
	}
	s.LastSeen = at
	return s, nil
}
func SensorStale(sensors []Sensor, now time.Time) []Sensor {
	out := make([]Sensor, 0)
	for _, s := range sensors {
		if !s.Online(now) {
			out = append(out, s)
		}
	}
	return out
}
