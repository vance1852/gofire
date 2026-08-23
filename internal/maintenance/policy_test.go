package maintenance

import "testing"

func TestMaintenancePolicy(t *testing.T) {
	p := MaintenancePolicy{RequireInspection: true, MaxOpen: 2}
	if p.Validate() != nil || !p.Allows(true, true, 1) || p.Allows(false, true, 1) {
		t.Fatal("maintenance policy failed")
	}
}
