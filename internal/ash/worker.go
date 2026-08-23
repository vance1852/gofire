package ash

import (
	"context"
	"fmt"
	"github.com/vance1852/gofire/internal/repository"
	"time"
)

// Stabilizer is the boundary to the plant's physical stabilization process.
// Implementations may call equipment gateways or evaluate persisted lab data.
type Stabilizer interface {
	Stabilize(context.Context, int64, int) error
}

type StabilizerFunc func(context.Context, int64, int) error

func (f StabilizerFunc) Stabilize(ctx context.Context, lotID int64, attempt int) error {
	return f(ctx, lotID, attempt)
}

type StabilizationHandler struct {
	Store       *Repository
	Stabilizer  Stabilizer
	MaxAttempts int
	Clock       func() time.Time
}

func (h StabilizationHandler) Handle(ctx context.Context, job repository.Job) error {
	if h.Store == nil || h.Stabilizer == nil {
		return repository.Permanent(fmt.Errorf("stabilization handler is not configured"))
	}
	if _, err := h.Store.BeginStabilizationAttempt(ctx, job, h.now()); err != nil {
		return fmt.Errorf("begin stabilization attempt: %w", err)
	}
	operationCtx := context.WithoutCancel(ctx)
	if deadline, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		operationCtx, cancel = context.WithDeadline(operationCtx, deadline)
		defer cancel()
	}
	err := h.Stabilizer.Stabilize(operationCtx, job.AggregateID, job.Attempts)
	if err == nil {
		return nil
	}
	err = fmt.Errorf("stabilize ash lot %d: %w", job.AggregateID, err)
	maxAttempts := h.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	if repository.IsPermanent(err) || job.Attempts >= maxAttempts {
		return repository.Permanent(err)
	}
	return err
}

func (h StabilizationHandler) Finalize(ctx context.Context, job repository.Job, result error, now time.Time, retryDelay time.Duration) error {
	if h.Store == nil {
		return fmt.Errorf("ash repository is required")
	}
	return h.Store.FinalizeStabilization(ctx, job, result, now, retryDelay)
}

func (h StabilizationHandler) now() time.Time {
	if h.Clock != nil {
		return h.Clock()
	}
	return time.Now()
}
