package intake

import "testing"

func TestAcceptanceLimits(t *testing.T) {
	l := AcceptanceLimits{MinKG: 10, MaxKG: 100, MaxMoisture: 20}
	if l.Validate() != nil || !l.Accept(50, 10) || l.Accept(5, 10) || l.Clamp(5) != 10 {
		t.Fatal("limits failed")
	}
}
