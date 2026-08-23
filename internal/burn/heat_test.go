package burn

import (
	"testing"
	"time"
)

func TestHeat(t *testing.T) {
	now := time.Now()
	points := []HeatPoint{{At: now, Temperature: 900, Oxygen: 8, Pressure: 1}, {At: now.Add(time.Minute), Temperature: 700, Oxygen: 8, Pressure: 1}}
	if PeakTemperature(points) != 900 || !PressureStable(points, 0, 2) || !CoolingReady(points, 700) {
		t.Fatal("heat calculations incorrect")
	}
	if DurationAbove(points, 800) != time.Minute {
		t.Fatal("duration incorrect")
	}
}
func TestHeatValidation(t *testing.T) {
	if ValidateHeatPoint(HeatPoint{Temperature: -1}) == nil {
		t.Fatal("negative heat accepted")
	}
	if SafetyWindow(time.Now(), time.Now().Add(25*time.Hour)) {
		t.Fatal("long safety window accepted")
	}
}
