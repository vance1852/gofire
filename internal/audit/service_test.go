package audit

import (
	"context"
	"testing"
)

func TestAuditServiceRequiresIdentity(t *testing.T) {
	if err := (Service{}).Record(context.Background(), Event{}); err == nil {
		t.Fatal("incomplete audit accepted")
	}
}
