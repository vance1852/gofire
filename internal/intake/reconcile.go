package intake

import "fmt"

type Reconciliation struct{ Declared, Weighed, Accepted float64 }

func (r Reconciliation) Validate() error {
	if r.Declared <= 0 || r.Weighed < 0 || r.Accepted < 0 {
		return fmt.Errorf("reconciliation values invalid")
	}
	if r.Accepted > r.Weighed || r.Weighed > r.Declared*1.1 {
		return fmt.Errorf("reconciliation mismatch")
	}
	return nil
}
func (r Reconciliation) Variance() float64 { return r.Weighed - r.Declared }
func (r Reconciliation) Balanced(tolerance float64) bool {
	return r.Validate() == nil && r.Variance() <= tolerance && r.Variance() >= -tolerance
}
