package auth

import "testing"

func TestPasswordRules(t *testing.T) {
	if ValidatePassword("short") == nil || ValidatePassword("passwordpassword") == nil {
		t.Fatal("weak password accepted")
	}
	if ValidatePassword("a-strong-password") != nil {
		t.Fatal("valid password rejected")
	}
	if !SameRole(RoleAdmin, RoleOperator, RoleAdmin) || SameRole(RoleOperator, RoleCompliance) {
		t.Fatal("role comparison mismatch")
	}
}
