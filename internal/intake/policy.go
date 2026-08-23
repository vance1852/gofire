package intake

import "fmt"

type IntakePolicy struct {
	RequirePermit, RequireWeighing, RejectUnknown bool
	MaxConcurrent                                 int
}

func (p IntakePolicy) Validate() error {
	if p.MaxConcurrent < 1 {
		return fmt.Errorf("max concurrent must be positive")
	}
	return nil
}
func (p IntakePolicy) Allows(permit, weighed, known bool) bool {
	return p.Validate() == nil && (!p.RequirePermit || permit) && (!p.RequireWeighing || weighed) && (!p.RejectUnknown || known)
}
func (p IntakePolicy) Capacity() int { return p.MaxConcurrent }
