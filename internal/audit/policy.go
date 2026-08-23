package audit

import "fmt"

type AuditPolicy struct {
	RequireRequestID, RequireActor bool
	RetentionDays                  int
}

func (p AuditPolicy) Validate() error {
	if p.RetentionDays < 1 {
		return fmt.Errorf("audit policy invalid")
	}
	return nil
}
func (p AuditPolicy) Allows(requestID string, actor bool) bool {
	return p.Validate() == nil && (!p.RequireRequestID || requestID != "") && (!p.RequireActor || actor)
}
func (p AuditPolicy) Retention() int { return p.RetentionDays }
