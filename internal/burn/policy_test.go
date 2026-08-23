package burn

import "testing"

func TestBurnPolicy(t *testing.T) {
	p := BurnPolicy{MinTemperature: 700, MaxTemperature: 1200, MaxBatchMinutes: 60}
	if p.Validate() != nil || !p.Within(900) || p.Within(1300) {
		t.Fatal("burn policy failed")
	}
}
