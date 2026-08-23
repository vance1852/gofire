package emission

import "testing"

func TestEmissionPolicy(t *testing.T) {
	p := EmissionPolicy{RequireCalibration: true, MaxGapMinutes: 5}
	if p.Validate() != nil || !p.Accepts(true, false) || p.Accepts(false, false) {
		t.Fatal("emission policy failed")
	}
}
