package ash

import (
	"fmt"
	"time"
)

type Sample struct {
	LotID       int64
	Quality     Quality
	CollectedAt time.Time
	CollectedBy int64
}

func (s Sample) Validate() error {
	if s.LotID <= 0 || s.CollectedBy <= 0 || s.CollectedAt.IsZero() {
		return fmt.Errorf("ash sample incomplete")
	}
	return s.Quality.Validate()
}
func SampleFresh(s Sample, now time.Time, maxAge time.Duration) bool {
	return !s.CollectedAt.IsZero() && !now.Before(s.CollectedAt) && now.Sub(s.CollectedAt) <= maxAge
}
func CompareSamples(a, b Sample) float64 { return a.Quality.Moisture - b.Quality.Moisture }
