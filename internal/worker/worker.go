package worker

import (
	"context"
	"database/sql"
	"errors"
	"github.com/vance1852/gofire/internal/repository"
	"log/slog"
	"time"
)

type Handler func(context.Context, repository.Job) error
type Finalizer func(context.Context, repository.Job, error, time.Time, time.Duration) error
type Worker struct {
	Jobs            repository.Jobs
	Kind            string
	Interval, Lease time.Duration
	Handler         Handler
	Finalizer       Finalizer
	Logger          *slog.Logger
	RetryBase       time.Duration
	RetryMax        time.Duration
	CleanupTimeout  time.Duration
	Clock           func() time.Time
}

func (w Worker) Run(ctx context.Context) error {
	if w.Interval <= 0 || w.Lease <= 0 || w.Handler == nil {
		return errors.New("worker configuration invalid")
	}
	ticker := time.NewTicker(w.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if _, err := w.RunOnce(ctx); err != nil {
				return err
			}
		}
	}
}

// RunOnce processes at most one eligible job. PostgreSQL is the authoritative
// clock for job availability and lease ownership across worker replicas.
func (w Worker) RunOnce(ctx context.Context) (bool, error) {
	if w.Lease <= 0 || w.Handler == nil {
		return false, errors.New("worker configuration invalid")
	}
	var job repository.Job
	var err error
	if w.Kind == "" {
		job, err = w.Jobs.Claim(ctx, w.Lease)
	} else {
		job, err = w.Jobs.ClaimKind(ctx, w.Kind, w.Lease)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	result := w.Handler(ctx, job)
	finishedAt := w.now()
	retryDelay := Backoff(job.Attempts-1, w.retryBase(), w.retryMax())
	cleanupTimeout := w.CleanupTimeout
	if cleanupTimeout <= 0 {
		cleanupTimeout = 5 * time.Second
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	finalizer := w.Finalizer
	if finalizer == nil {
		finalizer = func(ctx context.Context, job repository.Job, result error, _ time.Time, retryDelay time.Duration) error {
			return w.Jobs.CompleteLease(ctx, job, result, retryDelay)
		}
	}
	if err = finalizer(cleanupCtx, job, result, finishedAt, retryDelay); err != nil {
		return true, err
	}
	if result != nil {
		logger := w.Logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Error("worker job failed", "job_id", job.ID, "attempt", job.Attempts, "error", result)
	}
	if err = ctx.Err(); err != nil {
		return true, err
	}
	return true, nil
}

func (w Worker) now() time.Time {
	if w.Clock != nil {
		return w.Clock()
	}
	return time.Now()
}

func (w Worker) retryBase() time.Duration {
	if w.RetryBase > 0 {
		return w.RetryBase
	}
	return time.Second
}

func (w Worker) retryMax() time.Duration {
	if w.RetryMax > 0 {
		return w.RetryMax
	}
	return time.Minute
}
