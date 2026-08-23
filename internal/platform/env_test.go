package platform

import "testing"

func TestEnvHelpers(t *testing.T) {
	t.Setenv("GOFIRE_REQUIRED", "x")
	if value, err := RequiredEnv("GOFIRE_REQUIRED"); err != nil || value != "x" {
		t.Fatal("required env failed")
	}
	if OptionalEnv("MISSING", "fallback") != "fallback" || !BoolEnv("TRUE_VALUE", true) {
		t.Fatal("optional env failed")
	}
	if RedactDSN("password=secret host=db") == "password=secret host=db" {
		t.Fatal("DSN not redacted")
	}
}
