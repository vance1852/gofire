package intake

import (
	"fmt"
	"time"
)

type OperatingWindow struct {
	Start, End time.Time
	PlantID    int64
}

func (w OperatingWindow) Validate() error {
	if w.PlantID <= 0 || !w.End.After(w.Start) {
		return fmt.Errorf("operating window invalid")
	}
	return nil
}
func (w OperatingWindow) Contains(at time.Time) bool { return !at.Before(w.Start) && at.Before(w.End) }
func Intersect(a, b OperatingWindow) (OperatingWindow, error) {
	start := a.Start
	if b.Start.After(start) {
		start = b.Start
	}
	end := a.End
	if b.End.Before(end) {
		end = b.End
	}
	out := OperatingWindow{Start: start, End: end, PlantID: a.PlantID}
	if err := out.Validate(); err != nil {
		return OperatingWindow{}, err
	}
	return out, nil
}
