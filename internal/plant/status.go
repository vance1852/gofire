package plant

import "time"

type PlantStatus struct {
	PlantID   int64
	Online    bool
	CheckedAt time.Time
}

func (s PlantStatus) Healthy(now time.Time, maxAge time.Duration) bool {
	return s.PlantID > 0 && s.Online && !s.CheckedAt.IsZero() && now.Sub(s.CheckedAt) <= maxAge
}

func (s PlantStatus) Stale(now time.Time, maxAge time.Duration) bool {
	return !s.Healthy(now, maxAge)
}
