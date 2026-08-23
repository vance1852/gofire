package maintenance

import "testing"

func TestInspection(t *testing.T) {
	i := Inspection{Asset: "furnace", Inspector: "a", Passed: false, Findings: []string{"seal"}}
	if i.Validate() != nil || !i.RequiresWork() || i.FindingCount() != 1 {
		t.Fatal("inspection failed")
	}
}
