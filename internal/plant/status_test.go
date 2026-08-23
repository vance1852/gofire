package plant

import (
	"testing"
	"time"
)

func TestPlantStatus(t *testing.T) {
	now := time.Now()
	s := PlantStatus{PlantID: 1, Online: true, CheckedAt: now}
	if !s.Healthy(now, time.Minute) || !s.Stale(now.Add(time.Hour), time.Minute) {
		t.Fatal("plant status failed")
	}
}
