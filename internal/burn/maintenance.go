package burn

import (
	"fmt"
	"time"
)

type MaintenanceWindow struct {
	Start, End time.Time
	Furnace    string
	Reason     string
}

func (w MaintenanceWindow) Validate() error {
	if w.Furnace == "" || w.Reason == "" || !w.End.After(w.Start) {
		return fmt.Errorf("maintenance window invalid")
	}
	return nil
}
func Overlaps(a, b MaintenanceWindow) bool {
	return a.Furnace == b.Furnace && a.Start.Before(b.End) && b.Start.Before(a.End)
}
func MergeWindows(windows []MaintenanceWindow) []MaintenanceWindow {
	out := make([]MaintenanceWindow, 0, len(windows))
	for _, w := range windows {
		merged := false
		for i := range out {
			if Overlaps(out[i], w) || out[i].End.Equal(w.Start) {
				if w.End.After(out[i].End) {
					out[i].End = w.End
				}
				merged = true
				break
			}
		}
		if !merged {
			out = append(out, w)
		}
	}
	return out
}
