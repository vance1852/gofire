package compliance

import "fmt"

type CompliancePolicy struct {
	RequirePermit, RequireAudit bool
	MaxOpenAlerts               int
}

func (p CompliancePolicy) Validate() error {
	if p.MaxOpenAlerts < 1 {
		return fmt.Errorf("compliance policy invalid")
	}
	return nil
}
func (p CompliancePolicy) Allows(permit, audited bool, open int) bool {
	return p.Validate() == nil && open <= p.MaxOpenAlerts && (!p.RequirePermit || permit) && (!p.RequireAudit || audited)
}
func (p CompliancePolicy) AlertCapacity(open int) int {
	v := p.MaxOpenAlerts - open
	if v < 0 {
		return 0
	}
	return v
}
