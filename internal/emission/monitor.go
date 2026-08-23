package emission

import (
	"fmt"
	"sort"
	"time"
)

type Reading struct {
	Pollutant string
	Value     float64
	At        time.Time
}
type Incident struct {
	Pollutant       string
	FirstAt, LastAt time.Time
	Peak            float64
	Count           int
}

func GroupIncidents(readings []Reading, limits map[string]float64) []Incident {
	sort.Slice(readings, func(i, j int) bool { return readings[i].At.Before(readings[j].At) })
	result := map[string]Incident{}
	for _, r := range readings {
		limit, ok := limits[r.Pollutant]
		if !ok || r.Value <= limit {
			continue
		}
		incident := result[r.Pollutant]
		if incident.Count == 0 {
			incident = Incident{Pollutant: r.Pollutant, FirstAt: r.At, Peak: r.Value}
		}
		incident.LastAt = r.At
		incident.Count++
		if r.Value > incident.Peak {
			incident.Peak = r.Value
		}
		result[r.Pollutant] = incident
	}
	out := make([]Incident, 0, len(result))
	for _, v := range result {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pollutant < out[j].Pollutant })
	return out
}
func ValidateUnit(pollutant, unit string) error {
	expected := map[string]string{"NOx": "mg/Nm3", "SO2": "mg/Nm3", "dust": "mg/Nm3", "CO": "mg/Nm3"}
	expectedUnit, known := expected[pollutant]
	if !known || expectedUnit != unit {
		return fmt.Errorf("%w: unit %s is not valid for %s", ErrInvalidUnit, unit, pollutant)
	}
	return nil
}
func Duration(i Incident) time.Duration { return i.LastAt.Sub(i.FirstAt) }
