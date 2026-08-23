package audit

import (
	"fmt"
	"time"
)

type Filter struct {
	ObjectType, Action, Result string
	From, To                   *time.Time
	Limit, Offset              int
}

func (f Filter) Validate() error {
	if f.Limit < 0 || f.Limit > 500 {
		return fmt.Errorf("invalid audit limit")
	}
	if f.Offset < 0 {
		return fmt.Errorf("invalid audit offset")
	}
	if f.From != nil && f.To != nil && !f.To.After(*f.From) {
		return fmt.Errorf("audit time range is invalid")
	}
	return nil
}
func (f Filter) Match(e Record) bool {
	if f.ObjectType != "" && e.ObjectType != f.ObjectType {
		return false
	}
	if f.Action != "" && e.Action != f.Action {
		return false
	}
	if f.Result != "" && e.Result != f.Result {
		return false
	}
	if f.From != nil && e.CreatedAt.Before(*f.From) {
		return false
	}
	if f.To != nil && !e.CreatedAt.Before(*f.To) {
		return false
	}
	return true
}
