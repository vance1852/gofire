package platform

import "testing"

func TestDurationEnvRejectsNonPositive(t *testing.T) {
	t.Setenv("GOFIRE_X", "0s")
	if _, err := durationEnv("GOFIRE_X", 1); err == nil {
		t.Fatal("expected error")
	}
}
