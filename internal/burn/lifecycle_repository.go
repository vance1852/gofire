package burn

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrBatchNotFound            = errors.New("burn batch not found")
	ErrBatchVersionConflict     = errors.New("burn batch version conflict")
	ErrBatchStateConflict       = errors.New("burn batch state conflict")
	ErrActorForbidden           = errors.New("burn actor is not permitted for this plant")
	ErrLifecycleCommandRequired = errors.New("terminal burn transition requires a lifecycle command")
	ErrCriticalAlarmActive      = errors.New("active critical burn alarm")
	ErrAlarmNotFound            = errors.New("burn alarm not found")
	ErrAlarmVersionConflict     = errors.New("burn alarm version conflict")
	ErrRecoveryNotFound         = errors.New("burn recovery job not found")
	ErrRecoveryConflict         = errors.New("burn recovery job conflict")
	ErrRecoveryLeaseMismatch    = errors.New("burn recovery lease mismatch")
	ErrRecoveryLeaseExpired     = errors.New("burn recovery lease expired")
)

func (r Repository) RaiseAlarm(ctx context.Context, batchID, actorID int64, code string, level AlarmLevel, message string, at time.Time) (Alarm, error) {
	alarm, err := Raise(code, level, message, at)
	if err != nil {
		return Alarm{}, err
	}
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return Alarm{}, err
	}
	defer tx.Rollback()
	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return Alarm{}, fmt.Errorf("raise burn alarm: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actorID); err != nil {
		return Alarm{}, fmt.Errorf("raise burn alarm: %w", err)
	}
	if batch.Status == Completed {
		return Alarm{}, fmt.Errorf("raise burn alarm for completed batch: %w", ErrBatchStateConflict)
	}
	alarm.BatchID = batchID
	alarm.RaisedBy = actorID
	alarm.Version = 1
	err = tx.QueryRowContext(ctx, `
		INSERT INTO burn_alarms(batch_id,code,level,message,raised_at,raised_by)
		VALUES($1,$2,$3,$4,$5,$6)
		RETURNING id`, batchID, alarm.Code, alarm.Level, alarm.Message, alarm.RaisedAt, alarm.RaisedBy).Scan(&alarm.ID)
	if err != nil {
		return Alarm{}, fmt.Errorf("insert burn alarm: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Alarm{}, fmt.Errorf("commit burn alarm: %w", err)
	}
	return alarm, nil
}

func (r Repository) ClearAlarm(ctx context.Context, batchID, alarmID, version, actorID int64, at time.Time) (Alarm, error) {
	if at.IsZero() {
		return Alarm{}, fmt.Errorf("clear burn alarm: time is required")
	}
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return Alarm{}, err
	}
	defer tx.Rollback()
	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return Alarm{}, fmt.Errorf("clear burn alarm: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actorID); err != nil {
		return Alarm{}, fmt.Errorf("clear burn alarm: %w", err)
	}
	alarm, err := lockAlarm(ctx, tx, batchID, alarmID)
	if err != nil {
		return Alarm{}, fmt.Errorf("clear burn alarm: %w", err)
	}
	if alarm.Version != version {
		return Alarm{}, fmt.Errorf("clear burn alarm expected version %d, current %d: %w", version, alarm.Version, ErrAlarmVersionConflict)
	}
	if !alarm.Active() {
		return Alarm{}, fmt.Errorf("clear burn alarm: %w", ErrAlarmVersionConflict)
	}
	cleared, err := alarm.Clear(at)
	if err != nil {
		return Alarm{}, err
	}
	cleared.ClearedBy = &actorID
	cleared.Version++
	result, err := tx.ExecContext(ctx, `
		UPDATE burn_alarms
		SET cleared_at=$1,cleared_by=$2,version=version+1
		WHERE id=$3 AND batch_id=$4 AND version=$5 AND cleared_at IS NULL`, at, actorID, alarmID, batchID, version)
	if err != nil {
		return Alarm{}, fmt.Errorf("update burn alarm: %w", err)
	}
	if err = requireOneRow(result, ErrAlarmVersionConflict); err != nil {
		return Alarm{}, err
	}
	if err := tx.Commit(); err != nil {
		return Alarm{}, fmt.Errorf("commit cleared burn alarm: %w", err)
	}
	return cleared, nil
}

func (r Repository) CompleteSafely(ctx context.Context, batchID, version, actorID int64, at time.Time) (Batch, error) {
	if at.IsZero() {
		return Batch{}, fmt.Errorf("complete burn batch: time is required")
	}
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return Batch{}, err
	}
	defer tx.Rollback()
	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return Batch{}, fmt.Errorf("complete burn batch: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actorID); err != nil {
		return Batch{}, fmt.Errorf("complete burn batch: %w", err)
	}
	if err = requireBatchVersion(batch.Batch, version); err != nil {
		return Batch{}, fmt.Errorf("complete burn batch: %w", err)
	}
	updated, err := Advance(batch.Batch, Completed, at)
	if err != nil {
		return Batch{}, fmt.Errorf("complete burn batch: %w: %v", ErrBatchStateConflict, err)
	}
	var alarmCode string
	err = tx.QueryRowContext(ctx, `
		SELECT code FROM burn_alarms
		WHERE batch_id=$1 AND level='critical' AND cleared_at IS NULL
		ORDER BY raised_at,id LIMIT 1`, batchID).Scan(&alarmCode)
	if err == nil {
		return Batch{}, fmt.Errorf("complete burn batch with critical alarm %s: %w", alarmCode, ErrCriticalAlarmActive)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Batch{}, fmt.Errorf("check critical burn alarms: %w", err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE incineration_batches
		SET status='completed',completed_at=$1,version=version+1
		WHERE id=$2 AND version=$3 AND status='cooling'`, at, batchID, version)
	if err != nil {
		return Batch{}, fmt.Errorf("complete burn batch: %w", err)
	}
	if err = requireOneRow(result, ErrBatchVersionConflict); err != nil {
		return Batch{}, err
	}
	if err = insertBurnEvent(ctx, tx, batchID, "completed", &actorID, at, map[string]any{"previous_status": batch.Status}); err != nil {
		return Batch{}, err
	}
	if err := tx.Commit(); err != nil {
		return Batch{}, fmt.Errorf("commit burn completion: %w", err)
	}
	return updated, nil
}

func (r Repository) AbortWithRecovery(ctx context.Context, batchID, version, actorID int64, reason string, at time.Time) (Batch, RecoveryJob, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || at.IsZero() {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: reason and time are required")
	}
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	defer tx.Rollback()
	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actorID); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: %w", err)
	}
	recoveryAt, err := databaseNow(ctx, tx)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: %w", err)
	}
	if err = requireBatchVersion(batch.Batch, version); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: %w", err)
	}
	updated, err := Advance(batch.Batch, Aborted, at)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: %w: %v", ErrBatchStateConflict, err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE incineration_batches
		SET status='aborted',version=version+1
		WHERE id=$1 AND version=$2 AND status=$3`, batchID, version, batch.Status)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("persist burn abort: %w", err)
	}
	if err = requireOneRow(result, ErrBatchVersionConflict); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	job := RecoveryJob{BatchID: batchID, Status: RecoveryPending, Reason: reason, RequestedBy: &actorID, Version: 1, CreatedAt: recoveryAt}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO burn_recovery_jobs(batch_id,status,reason,requested_by,created_at)
		VALUES($1,'pending',$2,$3,$4)
		RETURNING id`, batchID, reason, actorID, recoveryAt).Scan(&job.ID)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("create burn recovery job: %w", err)
	}
	if err = insertBurnEvent(ctx, tx, batchID, "aborted", &actorID, at, map[string]any{"previous_status": batch.Status, "reason": reason, "recovery_job_id": job.ID}); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	if err = insertRecoveryEvent(ctx, tx, job.ID, batchID, "requested", "none", string(RecoveryPending), &actorID, recoveryAt, map[string]any{"reason": reason}); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("commit burn abort: %w", err)
	}
	return updated, job, nil
}

func (r Repository) ClaimRecovery(ctx context.Context, jobID, version, actorID int64, leaseToken string, leaseFor time.Duration) (RecoveryJob, error) {
	leaseToken = strings.TrimSpace(leaseToken)
	if leaseToken == "" || leaseFor <= 0 {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery: token and positive lease duration are required")
	}
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return RecoveryJob{}, err
	}
	defer tx.Rollback()
	batchID, err := recoveryJobBatchID(ctx, tx, jobID)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery: %w", err)
	}
	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actorID); err != nil {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery: %w", err)
	}
	if batch.Status != Aborted {
		return RecoveryJob{}, fmt.Errorf("claim recovery for batch in %s: %w", batch.Status, ErrRecoveryConflict)
	}
	job, err := lockRecoveryJob(ctx, tx, jobID)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery: %w", err)
	}
	if job.BatchID != batchID {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery job batch changed: %w", ErrRecoveryConflict)
	}
	dbNow, err := databaseNow(ctx, tx)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery: %w", err)
	}
	claimable := job.Status == RecoveryPending || (job.Status == RecoveryInProgress && job.LeaseUntil != nil && !job.LeaseUntil.After(dbNow))
	if job.Version != version || !claimable {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery expected available version %d, current %s version %d: %w", version, job.Status, job.Version, ErrRecoveryConflict)
	}
	previousStatus := job.Status
	leaseUntil := dbNow.Add(leaseFor)
	result, err := tx.ExecContext(ctx, `
		UPDATE burn_recovery_jobs
		SET status='in_progress',assigned_to=$1,lease_token=$2,lease_until=$3,version=version+1
		WHERE id=$4 AND version=$5
		  AND (status='pending' OR (status='in_progress' AND lease_until <= $6))`, actorID, leaseToken, leaseUntil, jobID, version, dbNow)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("persist burn recovery claim: %w", err)
	}
	if err = requireOneRow(result, ErrRecoveryConflict); err != nil {
		return RecoveryJob{}, err
	}
	job.Status = RecoveryInProgress
	job.AssignedTo = &actorID
	job.LeaseToken = &leaseToken
	job.LeaseUntil = &leaseUntil
	job.Version++
	if err = insertRecoveryEvent(ctx, tx, job.ID, job.BatchID, "claimed", string(previousStatus), string(RecoveryInProgress), &actorID, dbNow, map[string]any{"lease_until": leaseUntil}); err != nil {
		return RecoveryJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return RecoveryJob{}, fmt.Errorf("commit burn recovery claim: %w", err)
	}
	return job, nil
}

func (r Repository) ResumeRecoveredBatch(ctx context.Context, batchID, batchVersion, jobID, jobVersion, actorID int64, leaseToken string) (Batch, RecoveryJob, error) {
	leaseToken = strings.TrimSpace(leaseToken)
	if leaseToken == "" {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: lease token is required")
	}
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	defer tx.Rollback()
	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actorID); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", err)
	}
	job, err := lockRecoveryJob(ctx, tx, jobID)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", err)
	}
	if err = requireBatchVersion(batch.Batch, batchVersion); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", err)
	}
	if batch.Status != Aborted {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume batch in %s: %w", batch.Status, ErrBatchStateConflict)
	}
	if job.BatchID != batchID || job.Version != jobVersion || job.Status != RecoveryInProgress {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume with recovery job %d status %s version %d: %w", job.ID, job.Status, job.Version, ErrRecoveryConflict)
	}
	if job.AssignedTo == nil || *job.AssignedTo != actorID || job.LeaseToken == nil || *job.LeaseToken != leaseToken {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", ErrRecoveryLeaseMismatch)
	}
	dbNow, err := databaseNow(ctx, tx)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", err)
	}
	if job.LeaseUntil == nil || !job.LeaseUntil.After(dbNow) {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", ErrRecoveryLeaseExpired)
	}
	var activeCritical bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM burn_alarms WHERE batch_id=$1 AND level='critical' AND cleared_at IS NULL)`, batchID).Scan(&activeCritical); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("check recovery alarms: %w", err)
	}
	if activeCritical {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", ErrCriticalAlarmActive)
	}
	batchResult, err := tx.ExecContext(ctx, `
		UPDATE incineration_batches
		SET status='queued',started_at=NULL,completed_at=NULL,version=version+1
		WHERE id=$1 AND version=$2 AND status='aborted'`, batchID, batchVersion)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("persist resumed burn batch: %w", err)
	}
	if err = requireOneRow(batchResult, ErrBatchVersionConflict); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	jobResult, err := tx.ExecContext(ctx, `
		UPDATE burn_recovery_jobs
		SET status='completed',assigned_to=NULL,lease_token=NULL,lease_until=NULL,completed_at=$1,version=version+1
		WHERE id=$2 AND batch_id=$3 AND version=$4 AND status='in_progress'
		  AND assigned_to=$5 AND lease_token=$6 AND lease_until > $7`, dbNow, jobID, batchID, jobVersion, actorID, leaseToken, dbNow)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("complete burn recovery job: %w", err)
	}
	if err = requireOneRow(jobResult, ErrRecoveryConflict); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	updatedBatch := batch.Batch
	updatedBatch.Status = Queued
	updatedBatch.Version++
	updatedBatch.StartedAt = nil
	updatedBatch.CompletedAt = nil
	updatedJob := job
	updatedJob.Status = RecoveryCompleted
	updatedJob.AssignedTo = nil
	updatedJob.LeaseToken = nil
	updatedJob.LeaseUntil = nil
	updatedJob.CompletedAt = &dbNow
	updatedJob.Version++
	if err = insertBurnEvent(ctx, tx, batchID, "recovered", &actorID, dbNow, map[string]any{"previous_status": batch.Status, "recovery_job_id": job.ID}); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	if err = insertRecoveryEvent(ctx, tx, job.ID, batchID, "completed", string(RecoveryInProgress), string(RecoveryCompleted), &actorID, dbNow, map[string]any{"resulting_batch_status": Queued}); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("commit burn recovery: %w", err)
	}
	return updatedBatch, updatedJob, nil
}

func (r Repository) beginLifecycleTx(ctx context.Context) (*sql.Tx, error) {
	if r.DB == nil {
		return nil, fmt.Errorf("burn repository database is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin burn lifecycle transaction: %w", err)
	}
	return tx, nil
}

type lockedBatch struct {
	Batch
	PlantID int64
}

func lockBatch(ctx context.Context, tx *sql.Tx, batchID int64) (lockedBatch, error) {
	var batch lockedBatch
	err := tx.QueryRowContext(ctx, `
		SELECT id,plant_id,status,version,started_at,completed_at
		FROM incineration_batches WHERE id=$1 FOR UPDATE`, batchID).
		Scan(&batch.ID, &batch.PlantID, &batch.Status, &batch.Version, &batch.StartedAt, &batch.CompletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return lockedBatch{}, ErrBatchNotFound
	}
	if err != nil {
		return lockedBatch{}, err
	}
	return batch, nil
}

func requireActorForBatch(ctx context.Context, tx *sql.Tx, plantID, actorID int64) error {
	var actorPlantID int64
	var role string
	var active bool
	err := tx.QueryRowContext(ctx, `
		SELECT plant_id,role,active FROM users WHERE id=$1 FOR SHARE`, actorID).
		Scan(&actorPlantID, &role, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrActorForbidden
	}
	if err != nil {
		return fmt.Errorf("lock burn actor: %w", err)
	}
	if !active || actorPlantID != plantID || (role != "operator" && role != "admin") {
		return ErrActorForbidden
	}
	return nil
}

func recoveryJobBatchID(ctx context.Context, tx *sql.Tx, jobID int64) (int64, error) {
	var batchID int64
	err := tx.QueryRowContext(ctx, `SELECT batch_id FROM burn_recovery_jobs WHERE id=$1`, jobID).Scan(&batchID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrRecoveryNotFound
	}
	if err != nil {
		return 0, err
	}
	return batchID, nil
}

func databaseNow(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return time.Time{}, fmt.Errorf("read database clock: %w", err)
	}
	return now, nil
}

func lockAlarm(ctx context.Context, tx *sql.Tx, batchID, alarmID int64) (Alarm, error) {
	var alarm Alarm
	err := tx.QueryRowContext(ctx, `
		SELECT id,batch_id,code,level,message,raised_at,raised_by,cleared_at,cleared_by,version
		FROM burn_alarms WHERE id=$1 AND batch_id=$2 FOR UPDATE`, alarmID, batchID).
		Scan(&alarm.ID, &alarm.BatchID, &alarm.Code, &alarm.Level, &alarm.Message, &alarm.RaisedAt, &alarm.RaisedBy, &alarm.ClearedAt, &alarm.ClearedBy, &alarm.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return Alarm{}, ErrAlarmNotFound
	}
	if err != nil {
		return Alarm{}, err
	}
	return alarm, nil
}

func lockRecoveryJob(ctx context.Context, tx *sql.Tx, jobID int64) (RecoveryJob, error) {
	var job RecoveryJob
	err := tx.QueryRowContext(ctx, `
		SELECT id,batch_id,status,reason,requested_by,assigned_to,lease_token,lease_until,version,created_at,completed_at
		FROM burn_recovery_jobs WHERE id=$1 FOR UPDATE`, jobID).
		Scan(&job.ID, &job.BatchID, &job.Status, &job.Reason, &job.RequestedBy, &job.AssignedTo, &job.LeaseToken, &job.LeaseUntil, &job.Version, &job.CreatedAt, &job.CompletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return RecoveryJob{}, ErrRecoveryNotFound
	}
	if err != nil {
		return RecoveryJob{}, err
	}
	return job, nil
}

func requireBatchVersion(batch Batch, expected int64) error {
	if batch.Version != expected {
		return fmt.Errorf("expected version %d, current %d: %w", expected, batch.Version, ErrBatchVersionConflict)
	}
	return nil
}

func requireOneRow(result sql.Result, conflict error) error {
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return conflict
	}
	return nil
}

func insertBurnEvent(ctx context.Context, tx *sql.Tx, batchID int64, eventType string, actor *int64, at time.Time, details map[string]any) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("encode burn event: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO burn_events(batch_id,event_type,payload,occurred_at,actor_id)
		VALUES($1,$2,$3,$4,$5)`, batchID, eventType, payload, at, actor); err != nil {
		return fmt.Errorf("insert burn event: %w", err)
	}
	return nil
}

func insertRecoveryEvent(ctx context.Context, tx *sql.Tx, jobID, batchID int64, eventType, from, to string, actor *int64, at time.Time, details map[string]any) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("encode burn recovery event: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO burn_recovery_events(recovery_job_id,batch_id,event_type,from_status,to_status,actor_id,details,occurred_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, jobID, batchID, eventType, from, to, actor, payload, at); err != nil {
		return fmt.Errorf("insert burn recovery event: %w", err)
	}
	return nil
}
