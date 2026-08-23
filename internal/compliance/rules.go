package compliance

import (
	"fmt"
	"time"
)

type Window struct{ Start, End time.Time }

func (w Window) Valid() bool { return w.End.After(w.Start) }
func BuildWindow(loc *time.Location, day time.Time) (Window, error) {
	if loc == nil {
		return Window{}, fmt.Errorf("timezone is required")
	}
	local := day.In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	return Window{Start: start, End: start.Add(24 * time.Hour)}, nil
}
func AllowedOverdue(now, due time.Time) bool { return due.IsZero() || !now.After(due) }
func Classify(exceeded int) string {
	if exceeded == 0 {
		return "compliant"
	}
	if exceeded < 3 {
		return "attention"
	}
	return "non_compliant"
}
