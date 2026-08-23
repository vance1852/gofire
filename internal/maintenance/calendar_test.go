package maintenance

import (
	"testing"
	"time"
)

func TestShifts(t *testing.T) {
	now := time.Now()
	s := Shift{Name: "day", Start: now, End: now.Add(8 * time.Hour), Capacity: 2}
	if s.Validate() != nil || !InShift(s, now.Add(time.Hour)) || len(AvailableShifts([]Shift{s}, now)) != 1 {
		t.Fatal("shift invalid")
	}
}
