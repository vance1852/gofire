package burn

import (
	"context"
	"fmt"
	"time"
)

type LifecycleRepository interface {
	RaiseAlarm(context.Context, int64, int64, string, AlarmLevel, string, time.Time) (Alarm, error)
	ClearAlarm(context.Context, int64, int64, int64, int64, time.Time) (Alarm, error)
	CompleteSafely(context.Context, int64, int64, *int64, time.Time) (Batch, error)
	AbortWithRecovery(context.Context, int64, int64, *int64, string, time.Time) (Batch, RecoveryJob, error)
	ClaimRecovery(context.Context, int64, int64, int64, string, time.Time, time.Time) (RecoveryJob, error)
	ResumeRecoveredBatch(context.Context, int64, int64, int64, int64, int64, string, time.Time) (Batch, RecoveryJob, error)
}

type LifecycleService struct {
	Repository LifecycleRepository
	Clock      func() time.Time
}

func (s LifecycleService) RaiseAlarm(ctx context.Context, batchID, actorID int64, code string, level AlarmLevel, message string) (Alarm, error) {
	if err := s.ready(ctx); err != nil {
		return Alarm{}, err
	}
	alarm, err := s.Repository.RaiseAlarm(ctx, batchID, actorID, code, level, message, s.now())
	if err != nil {
		return Alarm{}, fmt.Errorf("raise burn safety alarm: %w", err)
	}
	return alarm, nil
}

func (s LifecycleService) ClearAlarm(ctx context.Context, batchID, alarmID, version, actorID int64) (Alarm, error) {
	if err := s.ready(ctx); err != nil {
		return Alarm{}, err
	}
	alarm, err := s.Repository.ClearAlarm(ctx, batchID, alarmID, version, actorID, s.now())
	if err != nil {
		return Alarm{}, fmt.Errorf("clear burn safety alarm: %w", err)
	}
	return alarm, nil
}

func (s LifecycleService) Complete(ctx context.Context, batchID, version int64, actorID int64) (Batch, error) {
	if err := s.ready(ctx); err != nil {
		return Batch{}, err
	}
	batch, err := s.Repository.CompleteSafely(ctx, batchID, version, &actorID, s.now())
	if err != nil {
		return Batch{}, fmt.Errorf("complete incineration safely: %w", err)
	}
	return batch, nil
}

func (s LifecycleService) Abort(ctx context.Context, batchID, version, actorID int64, reason string) (Batch, RecoveryJob, error) {
	if err := s.ready(ctx); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	batch, job, err := s.Repository.AbortWithRecovery(ctx, batchID, version, &actorID, reason, s.now())
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort incineration for recovery: %w", err)
	}
	return batch, job, nil
}

func (s LifecycleService) ClaimRecovery(ctx context.Context, jobID, version, actorID int64, leaseToken string, leaseFor time.Duration) (RecoveryJob, error) {
	if err := s.ready(ctx); err != nil {
		return RecoveryJob{}, err
	}
	if leaseFor <= 0 {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery: lease duration must be positive")
	}
	now := s.now()
	job, err := s.Repository.ClaimRecovery(ctx, jobID, version, actorID, leaseToken, now.Add(leaseFor), now)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery work: %w", err)
	}
	return job, nil
}

func (s LifecycleService) Resume(ctx context.Context, batchID, batchVersion, jobID, jobVersion, actorID int64, leaseToken string) (Batch, RecoveryJob, error) {
	if err := s.ready(ctx); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	batch, job, err := s.Repository.ResumeRecoveredBatch(ctx, batchID, batchVersion, jobID, jobVersion, actorID, leaseToken, s.now())
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume recovered incineration: %w", err)
	}
	return batch, job, nil
}

func (s LifecycleService) ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.Repository == nil {
		return fmt.Errorf("burn lifecycle repository is nil")
	}
	return nil
}

func (s LifecycleService) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}
