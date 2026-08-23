package maintenance

import "fmt"

type MaintenancePolicy struct {
	RequireInspection, RequirePartsCheck bool
	MaxOpen                              int
}

func (p MaintenancePolicy) Validate() error {
	if p.MaxOpen < 1 {
		return fmt.Errorf("maintenance policy invalid")
	}
	return nil
}
func (p MaintenancePolicy) Allows(inspected, partsOK bool, open int) bool {
	return p.Validate() == nil && open < p.MaxOpen && (!p.RequireInspection || inspected) && (!p.RequirePartsCheck || partsOK)
}
func (p MaintenancePolicy) Remaining(open int) int {
	remaining := p.MaxOpen - open
	if remaining < 0 {
		return 0
	}
	return remaining
}
