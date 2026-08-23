package intake

import "testing"

func TestIntakePolicy(t *testing.T) {
	p := IntakePolicy{RequirePermit: true, RequireWeighing: true, MaxConcurrent: 2}
	if p.Validate() != nil || !p.Allows(true, true, true) || p.Allows(false, true, true) {
		t.Fatal("intake policy failed")
	}
}
