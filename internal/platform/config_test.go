package platform

import (
	"testing"
	"time"
)

func TestDurationEnvRejectsNonPositive(t *testing.T) {
	t.Setenv("GOFIRE_X", "0s")
	if _, err := durationEnv("GOFIRE_X", 1); err == nil {
		t.Fatal("expected error")
	}
}

func TestLoadConfigAuthenticationCleanupDefaults(t *testing.T) {
	setRequiredConfigEnvironment(t)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuthCleanupInterval != 15*time.Minute || cfg.AuthRetention != 30*24*time.Hour || cfg.AuthCleanupBatch != 500 {
		t.Fatalf("authentication cleanup defaults = interval %s retention %s batch %d", cfg.AuthCleanupInterval, cfg.AuthRetention, cfg.AuthCleanupBatch)
	}
}

func TestLoadConfigRejectsInvalidAuthenticationCleanupSettings(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "zero interval", key: "GOFIRE_AUTH_CLEANUP_INTERVAL", value: "0s"},
		{name: "negative retention", key: "GOFIRE_AUTH_RETENTION", value: "-1h"},
		{name: "zero batch", key: "GOFIRE_AUTH_CLEANUP_BATCH", value: "0"},
		{name: "oversized batch", key: "GOFIRE_AUTH_CLEANUP_BATCH", value: "10001"},
		{name: "malformed batch", key: "GOFIRE_AUTH_CLEANUP_BATCH", value: "many"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setRequiredConfigEnvironment(t)
			t.Setenv(test.key, test.value)
			if _, err := LoadConfig(); err == nil {
				t.Fatalf("LoadConfig accepted %s=%q", test.key, test.value)
			}
		})
	}
}

func setRequiredConfigEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("GOFIRE_DATABASE_URL", "postgres://gofire.invalid/gofire")
	for _, key := range []string{
		"GOFIRE_LISTEN_ADDR",
		"GOFIRE_SHUTDOWN_TIMEOUT",
		"GOFIRE_WORKER_INTERVAL",
		"GOFIRE_WORKER_LEASE",
		"GOFIRE_AUTH_CLEANUP_INTERVAL",
		"GOFIRE_AUTH_RETENTION",
		"GOFIRE_AUTH_CLEANUP_BATCH",
		"GOFIRE_TIMEZONE",
	} {
		t.Setenv(key, "")
	}
}
