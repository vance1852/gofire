package dispatch

import "testing"

func TestDispatchPolicy(t *testing.T) {
	p := DispatchPolicy{RequirePermit: true, RequireSignature: true, MaxTransitHours: 2}
	if p.Validate() != nil || !p.Allows(true, true) || p.Allows(false, true) {
		t.Fatal("dispatch policy failed")
	}
}
