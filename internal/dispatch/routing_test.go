package dispatch

import (
	"testing"
	"time"
)

func TestRouting(t *testing.T) {
	stops := []Stop{{Code: "b", DistanceKM: 20}, {Code: "a", DistanceKM: 10}}
	if ValidateRoute(stops) != nil || RouteDistance(stops) != 30 {
		t.Fatal("route invalid")
	}
	optimized := Optimize(stops)
	if optimized[0].Code != "a" {
		t.Fatal("not optimized")
	}
	if ETA(time.Unix(0, 0), stops, 30).IsZero() {
		t.Fatal("ETA missing")
	}
}
