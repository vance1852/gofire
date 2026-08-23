package burn

import (
	"testing"
	"time"
)

func TestTemperatureWindowBoundary(t *testing.T) {
	start := time.Date(2026, 8, 23, 8, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	if WithinWindow(Parameters{SampledAt: end}, start, end) {
		t.Fatal("sample at exclusive window end was accepted")
	}
}
