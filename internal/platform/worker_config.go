package platform

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

type StabilizationWorkerConfig struct {
	DatabaseURL     string
	GatewayURL      string
	GatewayToken    string
	Interval        time.Duration
	Lease           time.Duration
	RequestTimeout  time.Duration
	ShutdownTimeout time.Duration
	MaxAttempts     int
}

func LoadStabilizationWorkerConfig() (StabilizationWorkerConfig, error) {
	databaseURL := strings.TrimSpace(os.Getenv("GOFIRE_DATABASE_URL"))
	gatewayURL := strings.TrimSpace(os.Getenv("GOFIRE_STABILIZER_URL"))
	gatewayToken := strings.TrimSpace(os.Getenv("GOFIRE_STABILIZER_TOKEN"))
	if databaseURL == "" || gatewayURL == "" || gatewayToken == "" {
		return StabilizationWorkerConfig{}, fmt.Errorf("GOFIRE_DATABASE_URL, GOFIRE_STABILIZER_URL and GOFIRE_STABILIZER_TOKEN are required")
	}
	parsedURL, err := url.Parse(gatewayURL)
	if err != nil || parsedURL.Host == "" || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
		return StabilizationWorkerConfig{}, fmt.Errorf("GOFIRE_STABILIZER_URL must be an absolute HTTP(S) URL")
	}
	interval, err := durationEnv("GOFIRE_WORKER_INTERVAL", 2*time.Second)
	if err != nil {
		return StabilizationWorkerConfig{}, err
	}
	lease, err := durationEnv("GOFIRE_WORKER_LEASE", 30*time.Second)
	if err != nil {
		return StabilizationWorkerConfig{}, err
	}
	requestTimeout, err := durationEnv("GOFIRE_STABILIZER_TIMEOUT", 20*time.Second)
	if err != nil {
		return StabilizationWorkerConfig{}, err
	}
	shutdownTimeout, err := durationEnv("GOFIRE_SHUTDOWN_TIMEOUT", 15*time.Second)
	if err != nil {
		return StabilizationWorkerConfig{}, err
	}
	maxAttempts, err := IntEnv("GOFIRE_STABILIZER_MAX_ATTEMPTS", 3)
	if err != nil || maxAttempts <= 0 {
		return StabilizationWorkerConfig{}, fmt.Errorf("GOFIRE_STABILIZER_MAX_ATTEMPTS must be a positive integer")
	}
	if requestTimeout >= lease {
		return StabilizationWorkerConfig{}, fmt.Errorf("GOFIRE_STABILIZER_TIMEOUT must be shorter than GOFIRE_WORKER_LEASE")
	}
	return StabilizationWorkerConfig{
		DatabaseURL: databaseURL, GatewayURL: gatewayURL, GatewayToken: gatewayToken,
		Interval: interval, Lease: lease, RequestTimeout: requestTimeout,
		ShutdownTimeout: shutdownTimeout, MaxAttempts: maxAttempts,
	}, nil
}
