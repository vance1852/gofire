package dispatch

import (
	"fmt"
	"sort"
	"time"
)

type Stop struct {
	Code       string
	DistanceKM float64
	Service    time.Duration
}

func RouteDistance(stops []Stop) float64 {
	total := 0.0
	for _, s := range stops {
		total += s.DistanceKM
	}
	return total
}
func ValidateRoute(stops []Stop) error {
	if len(stops) == 0 {
		return fmt.Errorf("route requires stops")
	}
	for _, s := range stops {
		if s.Code == "" || s.DistanceKM < 0 || s.Service < 0 {
			return fmt.Errorf("invalid route stop")
		}
	}
	return nil
}
func Optimize(stops []Stop) []Stop {
	out := append([]Stop(nil), stops...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].DistanceKM == out[j].DistanceKM {
			return out[i].Code < out[j].Code
		}
		return out[i].DistanceKM < out[j].DistanceKM
	})
	return out
}
func ETA(start time.Time, stops []Stop, speed float64) time.Time {
	if speed <= 0 {
		return start
	}
	duration := time.Duration(RouteDistance(stops) / speed * float64(time.Hour))
	for _, s := range stops {
		duration += s.Service
	}
	return start.Add(duration)
}
