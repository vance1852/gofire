package emission

import (
	"fmt"
	"sort"
	"time"
)

type Aggregate struct {
	Pollutant        string
	Samples          int
	Average, Maximum float64
	First, Last      time.Time
}

func AggregateReadings(readings []Reading) []Aggregate {
	groups := map[string][]Reading{}
	for _, r := range readings {
		groups[r.Pollutant] = append(groups[r.Pollutant], r)
	}
	out := make([]Aggregate, 0, len(groups))
	for pollutant, items := range groups {
		sort.Slice(items, func(i, j int) bool { return items[i].At.Before(items[j].At) })
		a := Aggregate{Pollutant: pollutant, Samples: len(items), First: items[0].At, Last: items[len(items)-1].At}
		for _, r := range items {
			a.Average += r.Value
			if r.Value > a.Maximum {
				a.Maximum = r.Value
			}
		}
		a.Average /= float64(a.Samples)
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pollutant < out[j].Pollutant })
	return out
}
func ValidateReading(r Reading) error {
	if r.Pollutant == "" || r.At.IsZero() {
		return fmt.Errorf("reading identity is incomplete")
	}
	if r.Value < 0 {
		return fmt.Errorf("reading cannot be negative")
	}
	return nil
}
func Resample(readings []Reading, interval time.Duration) []Reading {
	if interval <= 0 || len(readings) == 0 {
		return nil
	}
	sort.Slice(readings, func(i, j int) bool { return readings[i].At.Before(readings[j].At) })
	out := []Reading{readings[0]}
	for _, r := range readings[1:] {
		if r.At.Sub(out[len(out)-1].At) >= interval {
			out = append(out, r)
		}
	}
	return out
}
