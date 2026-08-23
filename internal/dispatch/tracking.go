package dispatch

import (
	"fmt"
	"time"
)

type TrackingEvent struct {
	Code, Status string
	At           time.Time
	Location     string
}

func (e TrackingEvent) Validate() error {
	if e.Code == "" || e.Status == "" || e.Location == "" || e.At.IsZero() {
		return fmt.Errorf("tracking event incomplete")
	}
	return nil
}
func LatestEvent(events []TrackingEvent) (TrackingEvent, error) {
	if len(events) == 0 {
		return TrackingEvent{}, fmt.Errorf("no tracking events")
	}
	latest := events[0]
	for _, e := range events[1:] {
		if e.At.After(latest.At) {
			latest = e
		}
	}
	return latest, nil
}
func IsDelivered(events []TrackingEvent) bool {
	latest, err := LatestEvent(events)
	return err == nil && latest.Status == "delivered"
}
