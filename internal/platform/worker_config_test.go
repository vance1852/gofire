package platform

import (
	"testing"
	"time"
)

func TestLoadStabilizationWorkerConfigValidatesLeaseBoundary(t *testing.T) {
	t.Setenv("GOFIRE_DATABASE_URL", "postgres://gofire@db/gofire")
	t.Setenv("GOFIRE_STABILIZER_URL", "https://equipment.example.test/plant")
	t.Setenv("GOFIRE_STABILIZER_TOKEN", "secret")
	t.Setenv("GOFIRE_WORKER_LEASE", "30s")
	t.Setenv("GOFIRE_STABILIZER_TIMEOUT", "10s")
	config, err := LoadStabilizationWorkerConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.Lease != 30*time.Second || config.RequestTimeout != 10*time.Second || config.MaxAttempts != 3 {
		t.Fatalf("config=%#v", config)
	}
	t.Setenv("GOFIRE_STABILIZER_TIMEOUT", "30s")
	if _, err = LoadStabilizationWorkerConfig(); err == nil {
		t.Fatal("request timeout equal to lease was accepted")
	}
}
