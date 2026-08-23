package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestPasswordRules(t *testing.T) {
	if ValidatePassword("short") == nil || ValidatePassword("passwordpassword") == nil {
		t.Fatal("weak password accepted")
	}
	if ValidatePassword("a-strong-password") != nil {
		t.Fatal("valid password rejected")
	}
	if ValidatePassword(strings.Repeat("x", 73)) == nil {
		t.Fatal("password longer than bcrypt's 72-byte boundary was accepted")
	}
	if ValidatePassword("\xff\xfe-not-valid") == nil {
		t.Fatal("invalid UTF-8 password was accepted")
	}
	if ValidatePassword("燃烧安全密码") != nil {
		t.Fatal("valid multibyte password was rejected by character count instead of UTF-8 byte count")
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
	if err := VerifyPassword(hash, "a-strong-password"+strings.Repeat("x", 60)); err != ErrInvalidCredentials {
		t.Fatalf("password beyond bcrypt boundary was accepted: %v", err)
	}
}

func TestLegacySHA256PasswordVerification(t *testing.T) {
	digest := sha256.Sum256([]byte("legacy-password"))
	legacy := hex.EncodeToString(digest[:])
	if err := VerifyPassword(legacy, "legacy-password"); err != nil {
		t.Fatalf("legacy password was not accepted for upgrade: %v", err)
	}
	if err := VerifyPassword(legacy, "different-password"); err != ErrInvalidCredentials {
		t.Fatalf("legacy wrong password error=%v", err)
	}
}

func TestLegacyPasswordMigrationPreservesHistoricalLengths(t *testing.T) {
	for _, password := range []string{"short", strings.Repeat("long", 40)} {
		digest := sha256.Sum256([]byte(password))
		legacy := hex.EncodeToString(digest[:])
		valid, needsMigration := verifyStoredPassword(legacy, password)
		if !valid || !needsMigration {
			t.Fatalf("legacy password length=%d valid=%v migration=%v", len(password), valid, needsMigration)
		}
		migrated, err := hashMigratedPassword(password)
		if err != nil {
			t.Fatal(err)
		}
		if err := VerifyPassword(migrated, password); err != nil {
			t.Fatalf("migrated password length=%d: %v", len(password), err)
		}
	}
}

func TestDummyPasswordHashHasProductionBcryptCost(t *testing.T) {
	cost, err := bcrypt.Cost([]byte(dummyPasswordHash))
	if err != nil {
		t.Fatal(err)
	}
	if cost != bcrypt.DefaultCost {
		t.Fatalf("dummy bcrypt cost=%d want=%d", cost, bcrypt.DefaultCost)
	}
}

func TestMalformedStoredPasswordHashesAreRejected(t *testing.T) {
	for _, hash := range []string{
		"not-a-password-hash",
		migratedLongPasswordPrefix + "not-a-bcrypt-hash",
		strings.Repeat("z", sha256.Size*2),
	} {
		valid, legacy := verifyStoredPassword(hash, "historical-secret")
		if valid || legacy {
			t.Fatalf("malformed hash %q returned valid=%v legacy=%v", hash, valid, legacy)
		}
	}
}
