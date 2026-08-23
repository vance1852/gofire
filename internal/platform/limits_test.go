package platform

import "testing"

func TestLimits(t *testing.T) {
	l := Limits{MaxBodyBytes: 1, MaxPageSize: 50, MaxBatchSize: 5}
	if l.Validate() != nil || l.ClampPage(100) != 50 || l.ClampPage(0) != 1 || !l.AcceptBatch(5) || l.AcceptBatch(6) {
		t.Fatal("limits mismatch")
	}
}
