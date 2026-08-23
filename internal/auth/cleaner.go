package auth

import (
	"context"
	"log/slog"
	"time"
)

type Cleaner struct {
	Service   Service
	Interval  time.Duration
	Retention time.Duration
	BatchSize int
	Logger    *slog.Logger
}

func (c Cleaner) Validate() error {
	if c.Service.Store == nil || c.Interval <= 0 || c.Retention <= 0 || c.BatchSize < 1 || c.BatchSize > 10000 {
		return ErrInvalidConfig
	}
	return nil
}

func (c Cleaner) RunOnce(ctx context.Context) (CleanupResult, error) {
	if err := c.Validate(); err != nil {
		return CleanupResult{}, err
	}
	return c.Service.CleanupAuthenticationState(ctx, c.Retention, c.BatchSize)
}

func (c Cleaner) Run(ctx context.Context) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return nil
	}
	c.cleanup(ctx)
	ticker := time.NewTicker(c.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			c.cleanup(ctx)
		}
	}
}

func (c Cleaner) cleanup(ctx context.Context) {
	result, err := c.RunOnce(ctx)
	if err != nil {
		if ctx.Err() == nil {
			c.logger().Error("authentication cleanup failed", "error", err)
		}
		return
	}
	if result.Sessions > 0 || result.LoginAttempts > 0 {
		c.logger().Info("authentication state cleaned", "sessions", result.Sessions, "login_attempts", result.LoginAttempts)
	}
}

func (c Cleaner) logger() *slog.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return slog.Default()
}
