package ash

import "testing"

func TestAshPolicy(t *testing.T) {
	p := AshPolicy{RequireQuality: true, RequireCertificate: true, MaxMoisture: 20}
	if p.Validate() != nil || !p.Allows(true, true, 10) || p.Allows(false, true, 10) {
		t.Fatal("ash policy failed")
	}
}
