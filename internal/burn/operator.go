package burn

import "fmt"

type Checklist struct {
	OperatorID int64
	Items      map[string]bool
}

func (c Checklist) Complete(required []string) bool {
	if c.OperatorID <= 0 {
		return false
	}
	for _, item := range required {
		if !c.Items[item] {
			return false
		}
	}
	return true
}
func (c Checklist) Validate(required []string) error {
	if c.OperatorID <= 0 {
		return fmt.Errorf("operator required")
	}
	if !c.Complete(required) {
		return fmt.Errorf("checklist incomplete")
	}
	return nil
}
func Mark(c Checklist, item string) Checklist {
	if c.Items == nil {
		c.Items = map[string]bool{}
	}
	c.Items[item] = true
	return c
}
