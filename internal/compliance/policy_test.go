package compliance

import "testing"

func TestCompliancePolicy(t *testing.T) {
	p := CompliancePolicy{RequirePermit: true, RequireAudit: true, MaxOpenAlerts: 2}
	if p.Validate() != nil || !p.Allows(true, true, 1) || p.Allows(false, true, 1) {
		t.Fatal("compliance policy failed")
	}
}
