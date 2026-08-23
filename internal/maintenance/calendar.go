package maintenance

import (
	"fmt"
	"time"
)

type Shift struct {
	Name       string
	Start, End time.Time
	Capacity   int
}

func (s Shift) Validate() error {
	if s.Name == "" || !s.End.After(s.Start) || s.Capacity < 1 {
		return fmt.Errorf("shift invalid")
	}
	return nil
}
func InShift(s Shift, at time.Time) bool { return !at.Before(s.Start) && at.Before(s.End) }
func AvailableShifts(shifts []Shift, at time.Time) []Shift {
	out := make([]Shift, 0)
	for _, s := range shifts {
		if InShift(s, at) {
			out = append(out, s)
		}
	}
	return out
}
func ShiftDuration(s Shift) time.Duration { return s.End.Sub(s.Start) }
