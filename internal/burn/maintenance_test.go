package burn

import (
	"testing"
	"time"
)

func TestMaintenanceWindows(t *testing.T) {
	now := time.Now()
	a := MaintenanceWindow{Start: now, End: now.Add(time.Hour), Furnace: "1", Reason: "inspection"}
	b := MaintenanceWindow{Start: now.Add(30 * time.Minute), End: now.Add(2 * time.Hour), Furnace: "1", Reason: "repair"}
	if a.Validate() != nil || !Overlaps(a, b) {
		t.Fatal("window mismatch")
	}
	if len(MergeWindows([]MaintenanceWindow{a, b})) != 1 {
		t.Fatal("windows not merged")
	}
}
