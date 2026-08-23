package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"time"
)

type Job struct {
	ID, AggregateID int64
	Kind, Status    string
	Attempts        int
	LeaseUntil      *time.Time
	LeaseToken      string
}
type Jobs struct{ DB *sql.DB }

// PermanentError tells the queue that a handler has exhausted its business
// retries. The wrapped error remains available to callers with errors.Is/As.
type PermanentError struct{ Err error }

func (e PermanentError) Error() string {
	if e.Err == nil {
		return "permanent worker job failure"
	}
	return e.Err.Error()
}
func (e PermanentError) Unwrap() error { return e.Err }
func Permanent(err error) error {
	if err == nil {
		return PermanentError{}
	}
	return PermanentError{Err: err}
}
func IsPermanent(err error) bool {
	var target PermanentError
	return errors.As(err, &target)
}

type execContext interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (j Jobs) Enqueue(ctx context.Context, kind string, id int64, at time.Time) error {
	return enqueue(ctx, j.DB, kind, id, at, true)
}

// EnqueueTx lets a business service commit its aggregate and job atomically.
func (j Jobs) EnqueueTx(ctx context.Context, tx *sql.Tx, kind string, id int64, at time.Time) error {
	return enqueue(ctx, tx, kind, id, at, false)
}

func enqueue(ctx context.Context, execer execContext, kind string, id int64, at time.Time, idempotent bool) error {
	if kind == "" || id <= 0 || at.IsZero() {
		return fmt.Errorf("worker job input invalid")
	}
	result, err := execer.ExecContext(ctx, `INSERT INTO worker_jobs(kind,aggregate_id,status,available_at) VALUES($1,$2,'queued',$3) ON CONFLICT(kind,aggregate_id) DO NOTHING`, kind, id, at)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if !idempotent && n != 1 {
		return ErrConflict
	}
	return nil
}

func (j Jobs) Claim(ctx context.Context, now time.Time, lease time.Duration) (Job, error) {
	return j.claim(ctx, "", now, lease)
}

func (j Jobs) ClaimKind(ctx context.Context, kind string, now time.Time, lease time.Duration) (Job, error) {
	if kind == "" {
		return Job{}, fmt.Errorf("worker job kind required")
	}
	return j.claim(ctx, kind, now, lease)
}

func (j Jobs) claim(ctx context.Context, kind string, now time.Time, lease time.Duration) (Job, error) {
	if lease <= 0 {
		return Job{}, fmt.Errorf("worker lease must be positive")
	}
	tx, err := j.DB.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	var out Job
	query := `SELECT id,kind,aggregate_id,attempts FROM worker_jobs WHERE (status='queued' OR status='retryable' OR (status='leased' AND lease_until <= $1)) AND available_at <= $1 ORDER BY available_at,id FOR UPDATE SKIP LOCKED LIMIT 1`
	args := []any{now}
	if kind != "" {
		query = `SELECT id,kind,aggregate_id,attempts FROM worker_jobs WHERE kind=$2 AND (status='queued' OR status='retryable' OR (status='leased' AND lease_until <= $1)) AND available_at <= $1 ORDER BY available_at,id FOR UPDATE SKIP LOCKED LIMIT 1`
		args = append(args, kind)
	}
	err = tx.QueryRowContext(ctx, query, args...).Scan(&out.ID, &out.Kind, &out.AggregateID, &out.Attempts)
	if err != nil {
		return out, err
	}
	until := now.Add(lease)
	token := uuid.NewString()
	_, err = tx.ExecContext(ctx, `UPDATE worker_jobs SET status='leased',attempts=attempts+1,lease_until=$1,lease_token=$2 WHERE id=$3`, until, token, out.ID)
	if err != nil {
		return out, err
	}
	out.Status = "leased"
	out.Attempts++
	out.LeaseToken = token
	out.LeaseUntil = &until
	return out, tx.Commit()
}

// CompleteLease commits a handler result only while the claimed lease is
// still owned by this worker. retryAt is the next eligible time for a retry.
func (j Jobs) CompleteLease(ctx context.Context, job Job, errValue error, now, retryAt time.Time) error {
	return completeLease(ctx, j.DB, job, errValue, now, retryAt)
}

// CompleteLeaseTx lets a domain repository commit its state changes and the
// queue outcome in one PostgreSQL transaction.
func (j Jobs) CompleteLeaseTx(ctx context.Context, tx *sql.Tx, job Job, errValue error, now, retryAt time.Time) error {
	return completeLease(ctx, tx, job, errValue, now, retryAt)
}

func completeLease(ctx context.Context, execer execContext, job Job, errValue error, now, retryAt time.Time) error {
	if job.ID <= 0 || job.LeaseToken == "" {
		return ErrLeaseLost
	}
	status := "succeeded"
	message := any(nil)
	available := now
	if errValue != nil {
		message = errValue.Error()
		if IsPermanent(errValue) {
			status = "failed"
		} else {
			status = "retryable"
			available = retryAt
		}
	}
	result, err := execer.ExecContext(ctx, `UPDATE worker_jobs SET status=$1,last_error=$2,lease_until=NULL,lease_token=NULL,available_at=$3 WHERE id=$4 AND status='leased' AND lease_token=$5 AND lease_until > $6`, status, message, available, job.ID, job.LeaseToken, now)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return ErrLeaseLost
	}
	return nil
}

// ReleaseLease makes a cancelled in-flight job eligible for another worker.
func (j Jobs) ReleaseLease(ctx context.Context, job Job, reason string, at time.Time) error {
	if job.ID <= 0 || job.LeaseToken == "" {
		return ErrLeaseLost
	}
	if at.IsZero() {
		at = time.Now()
	}
	result, err := j.DB.ExecContext(ctx, `UPDATE worker_jobs SET status='retryable',last_error=$1,lease_until=NULL,lease_token=NULL,available_at=$2 WHERE id=$3 AND status='leased' AND lease_token=$4 AND lease_until > $5`, reason, at, job.ID, job.LeaseToken, at)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return ErrLeaseLost
	}
	return nil
}
