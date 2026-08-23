package platform

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	DatabaseURL           string
	ListenAddr            string
	ShutdownTimeout       time.Duration
	WorkerInterval        time.Duration
	WorkerLease           time.Duration
	AuthCleanupInterval   time.Duration
	AuthRetention         time.Duration
	AuthCleanupBatch      int
	RecoveryWorkerUserID  int64
	RecoveryWorkerPlantID int64
	Timezone              *time.Location
}

func LoadConfig() (Config, error) {
	rawURL := os.Getenv("GOFIRE_DATABASE_URL")
	if rawURL == "" {
		return Config{}, fmt.Errorf("GOFIRE_DATABASE_URL is required")
	}
	addr := os.Getenv("GOFIRE_LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	timeout, err := durationEnv("GOFIRE_SHUTDOWN_TIMEOUT", 15*time.Second)
	if err != nil {
		return Config{}, err
	}
	interval, err := durationEnv("GOFIRE_WORKER_INTERVAL", 2*time.Second)
	if err != nil {
		return Config{}, err
	}
	lease, err := durationEnv("GOFIRE_WORKER_LEASE", 30*time.Second)
	if err != nil {
		return Config{}, err
	}
	authCleanupInterval, err := durationEnv("GOFIRE_AUTH_CLEANUP_INTERVAL", 15*time.Minute)
	if err != nil {
		return Config{}, err
	}
	authRetention, err := durationEnv("GOFIRE_AUTH_RETENTION", 30*24*time.Hour)
	if err != nil {
		return Config{}, err
	}
	authCleanupBatch, err := IntEnv("GOFIRE_AUTH_CLEANUP_BATCH", 500)
	if err != nil || authCleanupBatch < 1 || authCleanupBatch > 10000 {
		return Config{}, fmt.Errorf("GOFIRE_AUTH_CLEANUP_BATCH must be between 1 and 10000")
	}
	recoveryUserID, err := Int64Env("GOFIRE_RECOVERY_WORKER_USER_ID", 0)
	if err != nil || recoveryUserID < 0 {
		return Config{}, fmt.Errorf("GOFIRE_RECOVERY_WORKER_USER_ID must be non-negative")
	}
	recoveryPlantID, err := Int64Env("GOFIRE_RECOVERY_WORKER_PLANT_ID", 0)
	if err != nil || recoveryPlantID < 0 {
		return Config{}, fmt.Errorf("GOFIRE_RECOVERY_WORKER_PLANT_ID must be non-negative")
	}
	zone := os.Getenv("GOFIRE_TIMEZONE")
	if zone == "" {
		zone = "Asia/Shanghai"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return Config{}, fmt.Errorf("timezone: %w", err)
	}
	return Config{
		DatabaseURL: rawURL, ListenAddr: addr, ShutdownTimeout: timeout,
		WorkerInterval: interval, WorkerLease: lease,
		AuthCleanupInterval: authCleanupInterval, AuthRetention: authRetention, AuthCleanupBatch: authCleanupBatch,
		RecoveryWorkerUserID: recoveryUserID, RecoveryWorkerPlantID: recoveryPlantID,
		Timezone: loc,
	}, nil
}

func durationEnv(key string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("%s must be positive", key)
	}
	return parsed, nil
}

func IntEnv(key string, fallback int) (int, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return n, nil
}

func Int64Env(key string, fallback int64) (int64, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return n, nil
}
