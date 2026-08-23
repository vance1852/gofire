package ash

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/vance1852/gofire/internal/repository"
	"time"
)

type Repository struct{ DB *sql.DB }

const StabilizationJobKind = "ash_stabilization"

func (r Repository) Create(ctx context.Context, batchID int64, kind string, kg float64) (int64, error) {
	if kg <= 0 {
		return 0, fmt.Errorf("ash quantity must be positive")
	}
	var id int64
	err := r.DB.QueryRowContext(ctx, `INSERT INTO ash_lots(batch_id,ash_type,kg,status) VALUES($1,$2,$3,'created') RETURNING id`, batchID, kind, kg).Scan(&id)
	return id, err
}
func (r Repository) UpdateStatus(ctx context.Context, id int64, from, to Status) error {
	result, err := r.DB.ExecContext(ctx, `UPDATE ash_lots SET status=$1 WHERE id=$2 AND status=$3`, to, id, from)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return fmt.Errorf("ash status conflict")
	}
	return nil
}
func (r Repository) StartRun(ctx context.Context, lotID int64, at time.Time) (int64, error) {
	var id int64
	err := r.DB.QueryRowContext(ctx, `INSERT INTO stabilization_runs(ash_lot_id,status,attempt,started_at) VALUES($1,'running',1,$2) RETURNING id`, lotID, at).Scan(&id)
	return id, err
}
func (r Repository) FinishRun(ctx context.Context, id int64, passed bool, reason string, at time.Time) error {
	status := "failed"
	if passed {
		status = "passed"
	}
	_, err := r.DB.ExecContext(ctx, `UPDATE stabilization_runs SET status=$1,finished_at=$2,failure_reason=$3 WHERE id=$4 AND status='running'`, status, at, reason, id)
	return err
}

// QueueStabilization moves a created lot into stabilization and creates both
// its initial run and worker job in one transaction.
func (r Repository) QueueStabilization(ctx context.Context, lotID int64, at time.Time) (int64, error) {
	if lotID <= 0 || at.IsZero() {
		return 0, fmt.Errorf("stabilization request invalid")
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var status Status
	if err = tx.QueryRowContext(ctx, `SELECT status FROM ash_lots WHERE id=$1 FOR UPDATE`, lotID).Scan(&status); err != nil {
		return 0, err
	}
	if status != Created {
		return 0, fmt.Errorf("ash lot cannot enter stabilization from %s", status)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE ash_lots SET status='stabilizing' WHERE id=$1`, lotID); err != nil {
		return 0, err
	}
	var runID int64
	if err = tx.QueryRowContext(ctx, `INSERT INTO stabilization_runs(ash_lot_id,status,attempt) VALUES($1,'queued',0) RETURNING id`, lotID).Scan(&runID); err != nil {
		return 0, err
	}
	if err = (repository.Jobs{DB: r.DB}).EnqueueTx(ctx, tx, StabilizationJobKind, lotID, at); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return runID, nil
}

// BeginStabilizationAttempt validates the worker lease before marking a run
// active. An abandoned running attempt is closed when a later lease retries it.
func (r Repository) BeginStabilizationAttempt(ctx context.Context, job repository.Job, at time.Time) (int64, error) {
	if job.Kind != StabilizationJobKind || job.AggregateID <= 0 || job.Attempts <= 0 {
		return 0, fmt.Errorf("stabilization job invalid")
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = validateLease(ctx, tx, job); err != nil {
		return 0, err
	}
	var lotStatus Status
	if err = tx.QueryRowContext(ctx, `SELECT status FROM ash_lots WHERE id=$1 FOR UPDATE`, job.AggregateID).Scan(&lotStatus); err != nil {
		return 0, err
	}
	if lotStatus != Stabilizing {
		return 0, fmt.Errorf("ash lot is not stabilizing")
	}
	var runID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM stabilization_runs WHERE ash_lot_id=$1 AND status='running' AND attempt=$2 ORDER BY id DESC LIMIT 1 FOR UPDATE`, job.AggregateID, job.Attempts).Scan(&runID)
	if err == nil {
		return runID, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE stabilization_runs SET status='failed',finished_at=$1,failure_reason='worker lease expired' WHERE ash_lot_id=$2 AND status='running' AND attempt < $3`, at, job.AggregateID, job.Attempts); err != nil {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `UPDATE stabilization_runs SET status='running',attempt=$1,started_at=$2,finished_at=NULL,failure_reason=NULL WHERE id=(SELECT id FROM stabilization_runs WHERE ash_lot_id=$3 AND status='queued' ORDER BY id LIMIT 1 FOR UPDATE) RETURNING id`, job.Attempts, at, job.AggregateID).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `INSERT INTO stabilization_runs(ash_lot_id,status,attempt,started_at) VALUES($1,'running',$2,$3) RETURNING id`, job.AggregateID, job.Attempts, at).Scan(&runID)
	}
	if err != nil {
		return 0, err
	}
	return runID, tx.Commit()
}

// FinalizeStabilization commits the run result, lot outcome, and queue outcome
// atomically. A stale worker therefore cannot release or quarantine a lot.
func (r Repository) FinalizeStabilization(ctx context.Context, job repository.Job, result error, now time.Time, retryDelay time.Duration) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = validateLease(ctx, tx, job); err != nil {
		return err
	}
	var runID int64
	if err = tx.QueryRowContext(ctx, `SELECT id FROM stabilization_runs WHERE ash_lot_id=$1 AND status='running' AND attempt=$2 ORDER BY id DESC LIMIT 1 FOR UPDATE`, job.AggregateID, job.Attempts).Scan(&runID); err != nil {
		return err
	}
	var lotStatus Status
	if err = tx.QueryRowContext(ctx, `SELECT status FROM ash_lots WHERE id=$1 FOR UPDATE`, job.AggregateID).Scan(&lotStatus); err != nil {
		return err
	}
	if lotStatus != Stabilizing {
		return fmt.Errorf("ash lot is not stabilizing")
	}
	runStatus := "passed"
	reason := any(nil)
	nextLot := Released
	if result != nil {
		runStatus = "failed"
		reason = result.Error()
		nextLot = Stabilizing
		if repository.IsPermanent(result) {
			nextLot = Quarantined
		}
	}
	update, err := tx.ExecContext(ctx, `UPDATE stabilization_runs SET status=$1,finished_at=$2,failure_reason=$3 WHERE id=$4 AND status='running'`, runStatus, now, reason, runID)
	if err != nil {
		return err
	}
	n, _ := update.RowsAffected()
	if n != 1 {
		return fmt.Errorf("stabilization run state conflict")
	}
	if nextLot != Stabilizing {
		if _, err = tx.ExecContext(ctx, `UPDATE ash_lots SET status=$1 WHERE id=$2 AND status='stabilizing'`, nextLot, job.AggregateID); err != nil {
			return err
		}
	}
	if err = (repository.Jobs{DB: r.DB}).CompleteLeaseTx(ctx, tx, job, result, retryDelay); err != nil {
		return err
	}
	return tx.Commit()
}

func validateLease(ctx context.Context, tx *sql.Tx, job repository.Job) error {
	var status, token string
	var active bool
	err := tx.QueryRowContext(ctx, `
		SELECT status,lease_token::text,lease_until > clock_timestamp()
		FROM worker_jobs WHERE id=$1 FOR UPDATE`, job.ID).Scan(&status, &token, &active)
	if err != nil {
		return err
	}
	if status != "leased" || token != job.LeaseToken || !active {
		return repository.ErrLeaseLost
	}
	return nil
}
