package dispatch

import "fmt"

type DispatchPolicy struct {
	RequirePermit, RequireSignature bool
	MaxTransitHours                 int
}

func (p DispatchPolicy) Validate() error {
	if p.MaxTransitHours < 1 {
		return fmt.Errorf("dispatch policy invalid")
	}
	return nil
}
func (p DispatchPolicy) Allows(permit, signed bool) bool {
	return p.Validate() == nil && (!p.RequirePermit || permit) && (!p.RequireSignature || signed)
}
func (p DispatchPolicy) Deadline(start int64) int64 { return start + int64(p.MaxTransitHours)*3600 }
