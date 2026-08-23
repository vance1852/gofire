package dispatch

import (
	"testing"
	"time"
)

func TestTracking(t *testing.T) {
	now := time.Now()
	events := []TrackingEvent{{Code: "x", Status: "in_transit", Location: "a", At: now}, {Code: "x", Status: "delivered", Location: "b", At: now.Add(time.Hour)}}
	latest, err := LatestEvent(events)
	if err != nil || latest.Status != "delivered" || !IsDelivered(events) {
		t.Fatal("tracking mismatch")
	}
}
