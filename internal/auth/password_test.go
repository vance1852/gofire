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

func TestPasswordHashUsesAdaptiveBcryptVerification(t *testing.T) {
	hash, err := HashPassword("a-strong-password")
	if err != nil {
		t.Fatal(err)
	}
	if hash == "a-strong-password" || len(hash) < 4 || hash[:4] != "$2a$" {
		t.Fatalf("password was not stored as bcrypt: %q", hash)
	}
	if err := VerifyPassword(hash, "a-strong-password"); err != nil {
		t.Fatalf("correct password rejected: %v", err)
	}
	if err := VerifyPassword(hash, "another-password"); err != ErrInvalidCredentials {
		t.Fatalf("wrong password error = %v", err)
	}
}
