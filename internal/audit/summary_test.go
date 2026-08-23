package audit

import "testing"

func TestSummary(t *testing.T) {
	s := Summary{Total: 10, Success: 8, Failure: 2}
	if s.Validate() != nil || s.SuccessRate() != .8 {
		t.Fatal("summary failed")
	}
}
