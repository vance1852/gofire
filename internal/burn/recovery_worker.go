package burn

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// RecoveryWorker resumes aborted batches that are safe to put back into the
// furnace queue. Critical alarms remain a manual gate: the lease is released
// so another attempt can observe the cleared alarm later.
type RecoveryWorker struct {
	Service  *Service
	Actor    Actor
	Interval time.Duration
}

func NewRecoveryWorker(service *Service, actor Actor, interval time.Duration) (*RecoveryWorker, error) {
	if service == nil {
		return nil, fmt.Errorf("burn recovery worker service is nil")
	}
	if err := actor.validate(); err != nil {
		return nil, err
	}
	if interval <= 0 {
		return nil, fmt.Errorf("burn recovery worker interval must be positive")
	}
	return &RecoveryWorker{Service: service, Actor: actor, Interval: interval}, nil
}

func (w *RecoveryWorker) Run(ctx context.Context) error {
	if w == nil || w.Service == nil {
		return fmt.Errorf("burn recovery worker is not configured")
	}
	for {
		lease, err := w.Service.ClaimNextRecovery(ctx, w.Actor)
		if errors.Is(err, ErrRecoveryNotFound) {
			if err := waitRecoveryWorker(ctx, w.Interval); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		_, _, err = w.Service.Resume(ctx, w.Actor, lease.Job.BatchID, lease.Job.BatchVersion, lease.Job.ID, lease.Job.Version, lease.Token)
		if err == nil {
			continue
		}
		if errors.Is(err, ErrCriticalAlarmActive) {
			if _, releaseErr := w.Service.ReleaseRecovery(ctx, w.Actor, lease.Job.ID, lease.Job.Version, lease.Token); releaseErr != nil {
				return errors.Join(err, releaseErr)
			}
			if waitErr := waitRecoveryWorker(ctx, w.Interval); waitErr != nil {
				return waitErr
			}
			continue
		}
		return err
	}
}

func waitRecoveryWorker(ctx context.Context, interval time.Duration) error {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
