package audit

import "testing"

func TestAuditPolicy(t *testing.T) {
	p := AuditPolicy{RequireRequestID: true, RequireActor: true, RetentionDays: 30}
	if p.Validate() != nil || !p.Allows("r", true) || p.Allows("", true) {
		t.Fatal("audit policy failed")
	}
}
