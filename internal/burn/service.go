package burn

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"time"
)

const (
	DefaultRecoveryLeaseTTL = 5 * time.Minute
	MaxRecoveryLeaseTTL     = 30 * time.Minute
	recoveryTokenBytes      = 32
)

type Service struct {
	repository Repository
	leaseTTL   time.Duration
}

func NewService(repository Repository, leaseTTL time.Duration) (*Service, error) {
	if repository.DB == nil {
		return nil, fmt.Errorf("burn repository database is nil")
	}
	if leaseTTL == 0 {
		leaseTTL = DefaultRecoveryLeaseTTL
	}
	if leaseTTL < time.Second || leaseTTL > MaxRecoveryLeaseTTL {
		return nil, fmt.Errorf("burn recovery lease duration must be between one second and %s", MaxRecoveryLeaseTTL)
	}
	return &Service{repository: repository, leaseTTL: leaseTTL}, nil
}

func (s *Service) Move(ctx context.Context, actor Actor, batchID, version int64, next Status) (Batch, error) {
	if err := s.ready(ctx, actor); err != nil {
		return Batch{}, err
	}
	if next == Completed || next == Aborted {
		return Batch{}, fmt.Errorf("transition burn batch to %s: %w", next, ErrLifecycleCommandRequired)
	}
	batch, err := s.repository.transition(ctx, batchID, version, actor, next)
	if err != nil {
		return Batch{}, fmt.Errorf("move incineration batch: %w", err)
	}
	return batch, nil
}

func (s *Service) Events(ctx context.Context, actor Actor, batchID int64) ([]Event, error) {
	if err := s.ready(ctx, actor); err != nil {
		return nil, err
	}
	events, err := s.repository.events(ctx, batchID, actor)
	if err != nil {
		return nil, fmt.Errorf("list incineration batch events: %w", err)
	}
	return events, nil
}

func (s *Service) RaiseAlarm(ctx context.Context, actor Actor, batchID int64, code string, level AlarmLevel, message string) (Alarm, error) {
	if err := s.ready(ctx, actor); err != nil {
		return Alarm{}, err
	}
	code = strings.TrimSpace(code)
	message = strings.TrimSpace(message)
	if _, err := Raise(code, level, message, time.Unix(1, 0)); err != nil {
		return Alarm{}, err
	}
	alarm, err := s.repository.raiseAlarm(ctx, batchID, actor, code, level, message)
	if err != nil {
		return Alarm{}, fmt.Errorf("raise burn safety alarm: %w", err)
	}
	return alarm, nil
}

func (s *Service) ClearAlarm(ctx context.Context, actor Actor, batchID, alarmID, version int64) (Alarm, error) {
	if err := s.ready(ctx, actor); err != nil {
		return Alarm{}, err
	}
	alarm, err := s.repository.clearAlarm(ctx, batchID, alarmID, version, actor)
	if err != nil {
		return Alarm{}, fmt.Errorf("clear burn safety alarm: %w", err)
	}
	return alarm, nil
}

func (s *Service) Complete(ctx context.Context, actor Actor, batchID, version int64) (Batch, error) {
	if err := s.ready(ctx, actor); err != nil {
		return Batch{}, err
	}
	batch, err := s.repository.completeSafely(ctx, batchID, version, actor)
	if err != nil {
		return Batch{}, fmt.Errorf("complete incineration safely: %w", err)
	}
	return batch, nil
}

func (s *Service) Abort(ctx context.Context, actor Actor, batchID, version int64, reason string) (Batch, RecoveryJob, error) {
	if err := s.ready(ctx, actor); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: reason is required")
	}
	batch, job, err := s.repository.abortWithRecovery(ctx, batchID, version, actor, reason)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort incineration for recovery: %w", err)
	}
	return batch, job, nil
}

func (s *Service) ClaimRecovery(ctx context.Context, actor Actor, jobID, version int64) (RecoveryLease, error) {
	if err := s.ready(ctx, actor); err != nil {
		return RecoveryLease{}, err
	}
	token, digest, err := newRecoveryToken()
	if err != nil {
		return RecoveryLease{}, fmt.Errorf("generate burn recovery lease: %w", err)
	}
	job, err := s.repository.claimRecovery(ctx, jobID, version, actor, digest, s.leaseTTL)
	if err != nil {
		return RecoveryLease{}, fmt.Errorf("claim burn recovery work: %w", err)
	}
	return RecoveryLease{Job: job, Token: token}, nil
}

// ClaimNextRecovery is the restart-safe entry point for a recovery worker. It
// discovers the oldest pending or expired lease in the actor's plant and
// returns a fresh opaque token.
func (s *Service) ClaimNextRecovery(ctx context.Context, actor Actor) (RecoveryLease, error) {
	if err := s.ready(ctx, actor); err != nil {
		return RecoveryLease{}, err
	}
	token, digest, err := newRecoveryToken()
	if err != nil {
		return RecoveryLease{}, fmt.Errorf("generate burn recovery lease: %w", err)
	}
	job, err := s.repository.claimNextRecovery(ctx, actor, digest, s.leaseTTL)
	if err != nil {
		return RecoveryLease{}, fmt.Errorf("claim next burn recovery work: %w", err)
	}
	return RecoveryLease{Job: job, Token: token}, nil
}

func (s *Service) RenewRecovery(ctx context.Context, actor Actor, jobID, version int64, token string) (RecoveryJob, error) {
	if err := s.ready(ctx, actor); err != nil {
		return RecoveryJob{}, err
	}
	digest, err := recoveryTokenDigest(token)
	if err != nil {
		return RecoveryJob{}, err
	}
	job, err := s.repository.renewRecovery(ctx, jobID, version, actor, digest, s.leaseTTL)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("renew burn recovery lease: %w", err)
	}
	return job, nil
}

func (s *Service) ReleaseRecovery(ctx context.Context, actor Actor, jobID, version int64, token string) (RecoveryJob, error) {
	if err := s.ready(ctx, actor); err != nil {
		return RecoveryJob{}, err
	}
	digest, err := recoveryTokenDigest(token)
	if err != nil {
		return RecoveryJob{}, err
	}
	job, err := s.repository.releaseRecovery(ctx, jobID, version, actor, digest)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("release burn recovery lease: %w", err)
	}
	return job, nil
}

func (s *Service) Resume(ctx context.Context, actor Actor, batchID, batchVersion, jobID, jobVersion int64, token string) (Batch, RecoveryJob, error) {
	if err := s.ready(ctx, actor); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	digest, err := recoveryTokenDigest(token)
	if err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	batch, job, err := s.repository.resumeRecoveredBatch(ctx, batchID, batchVersion, jobID, jobVersion, actor, digest)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume recovered incineration: %w", err)
	}
	return batch, job, nil
}

func (s *Service) ready(ctx context.Context, actor Actor) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.repository.DB == nil {
		return fmt.Errorf("burn service is not configured")
	}
	return actor.validate()
}

func newRecoveryToken() (string, []byte, error) {
	raw := make([]byte, recoveryTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	return token, sum[:], nil
}

func recoveryTokenDigest(token string) ([]byte, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("burn recovery lease token is required: %w", ErrRecoveryLeaseMismatch)
	}
	sum := sha256.Sum256([]byte(token))
	return sum[:], nil
}
