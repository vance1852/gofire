package emission

import (
	"fmt"
	"time"
)

type Alert struct {
	ID                 int64
	Pollutant          string
	Level              string
	OpenedAt, ClosedAt *time.Time
	AcknowledgedBy     *int64
}

func (a Alert) Open() bool { return a.ClosedAt == nil }
func (a Alert) Validate() error {
	if a.ID <= 0 || a.Pollutant == "" {
		return fmt.Errorf("alert identity required")
	}
	if a.Level != "warning" && a.Level != "critical" {
		return fmt.Errorf("alert level invalid")
	}
	return nil
}
func OpenAlert(id int64, pollutant string, v Verdict, at time.Time) Alert {
	level := "warning"
	if v == Exceeded && pollutant == "dioxin" {
		level = "critical"
	}
	return Alert{ID: id, Pollutant: pollutant, Level: level, OpenedAt: &at}
}
func (a Alert) Acknowledge(user int64) Alert { a.AcknowledgedBy = &user; return a }
func (a Alert) Close(at time.Time) (Alert, error) {
	if !a.Open() {
		return a, fmt.Errorf("alert is closed")
	}
	if a.OpenedAt != nil && at.Before(*a.OpenedAt) {
		return a, fmt.Errorf("close precedes open")
	}
	a.ClosedAt = &at
	return a, nil
}
