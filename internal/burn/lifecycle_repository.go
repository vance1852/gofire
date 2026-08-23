package burn

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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

func (r Repository) transition(ctx context.Context, batchID, version int64, actor Actor, next Status) (Batch, error) {
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return Batch{}, err
	}
	defer tx.Rollback()

	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return Batch{}, fmt.Errorf("transition burn batch: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actor); err != nil {
		return Batch{}, fmt.Errorf("transition burn batch: %w", err)
	}
	dbNow, err := databaseNow(ctx, tx)
	if err != nil {
		return Batch{}, fmt.Errorf("transition burn batch: %w", err)
	}
	if err = requireBatchVersion(batch.Batch, version); err != nil {
		return Batch{}, fmt.Errorf("transition burn batch: %w", err)
	}
	updated, err := Advance(batch.Batch, next, dbNow)
	if err != nil {
		return Batch{}, fmt.Errorf("transition burn batch: %w: %v", ErrBatchStateConflict, err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE incineration_batches
		SET status=$1,version=version+1,
			started_at=CASE WHEN $1='burning' THEN $2 ELSE started_at END
		WHERE id=$3 AND version=$4 AND status=$5`, next, dbNow, batchID, version, batch.Status)
	if err != nil {
		return Batch{}, fmt.Errorf("persist burn batch transition: %w", contextDatabaseError(ctx, err))
	}
	if err = requireOneRow(result, ErrBatchVersionConflict); err != nil {
		return Batch{}, err
	}
	if err = insertBurnEvent(ctx, tx, batch.PlantID, batchID, string(next), actor.UserID, dbNow, map[string]any{"previous_status": batch.Status}); err != nil {
		return Batch{}, err
	}
	if err = tx.Commit(); err != nil {
		return Batch{}, fmt.Errorf("commit burn batch transition: %w", contextDatabaseError(ctx, err))
	}
	return updated, nil
}

func (r Repository) events(ctx context.Context, batchID int64, actor Actor) ([]Event, error) {
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	batch, err := lockBatchForRead(ctx, tx, batchID)
	if err != nil {
		return nil, fmt.Errorf("list burn events: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actor); err != nil {
		return nil, fmt.Errorf("list burn events: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT event_type,payload,occurred_at,actor_id
		FROM burn_events
		WHERE batch_id=$1 AND plant_id=$2
		ORDER BY occurred_at,id`, batchID, batch.PlantID)
	if err != nil {
		return nil, contextDatabaseError(ctx, err)
	}
	defer rows.Close()
	var result []Event
	for rows.Next() {
		var event Event
		if err = rows.Scan(&event.Type, &event.Payload, &event.At, &event.ActorID); err != nil {
			return nil, contextDatabaseError(ctx, err)
		}
		result = append(result, event)
	}
	if err = contextDatabaseError(ctx, rows.Err()); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, contextDatabaseError(ctx, err)
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit burn event read: %w", contextDatabaseError(ctx, err))
	}
	return result, nil
}

func (r Repository) raiseAlarm(ctx context.Context, batchID int64, actor Actor, code string, level AlarmLevel, message string) (Alarm, error) {
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return Alarm{}, err
	}
	defer tx.Rollback()

	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return Alarm{}, fmt.Errorf("raise burn alarm: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actor); err != nil {
		return Alarm{}, fmt.Errorf("raise burn alarm: %w", err)
	}
	dbNow, err := databaseNow(ctx, tx)
	if err != nil {
		return Alarm{}, fmt.Errorf("raise burn alarm: %w", err)
	}
	if batch.Status == Completed {
		return Alarm{}, fmt.Errorf("raise burn alarm for completed batch: %w", ErrBatchStateConflict)
	}
	alarm, err := Raise(code, level, message, dbNow)
	if err != nil {
		return Alarm{}, err
	}
	alarm.BatchID = batchID
	alarm.RaisedBy = actor.UserID
	alarm.Version = 1
	err = tx.QueryRowContext(ctx, `
		INSERT INTO burn_alarms(plant_id,batch_id,code,level,message,raised_at,raised_by)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		RETURNING id`, batch.PlantID, batchID, alarm.Code, alarm.Level, alarm.Message, alarm.RaisedAt, alarm.RaisedBy).Scan(&alarm.ID)
	if err != nil {
		return Alarm{}, fmt.Errorf("insert burn alarm: %w", contextDatabaseError(ctx, err))
	}
	if err = insertBurnEvent(ctx, tx, batch.PlantID, batchID, "alarm_raised", actor.UserID, dbNow, map[string]any{
		"alarm_id": alarm.ID,
		"code":     alarm.Code,
		"level":    alarm.Level,
	}); err != nil {
		return Alarm{}, err
	}
	if err = tx.Commit(); err != nil {
		return Alarm{}, fmt.Errorf("commit burn alarm: %w", contextDatabaseError(ctx, err))
	}
	return alarm, nil
}

func (r Repository) clearAlarm(ctx context.Context, batchID, alarmID, version int64, actor Actor) (Alarm, error) {
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return Alarm{}, err
	}
	defer tx.Rollback()

	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return Alarm{}, fmt.Errorf("clear burn alarm: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actor); err != nil {
		return Alarm{}, fmt.Errorf("clear burn alarm: %w", err)
	}
	alarm, alarmPlantID, err := lockAlarm(ctx, tx, batchID, alarmID)
	if err != nil {
		return Alarm{}, fmt.Errorf("clear burn alarm: %w", err)
	}
	if alarmPlantID != batch.PlantID {
		return Alarm{}, fmt.Errorf("clear burn alarm plant changed: %w", ErrAlarmVersionConflict)
	}
	dbNow, err := databaseNow(ctx, tx)
	if err != nil {
		return Alarm{}, fmt.Errorf("clear burn alarm: %w", err)
	}
	if alarm.Version != version || !alarm.Active() {
		return Alarm{}, fmt.Errorf("clear burn alarm expected active version %d, current %d: %w", version, alarm.Version, ErrAlarmVersionConflict)
	}
	cleared, err := alarm.Clear(dbNow)
	if err != nil {
		return Alarm{}, err
	}
	cleared.ClearedBy = &actor.UserID
	cleared.Version++
	result, err := tx.ExecContext(ctx, `
		UPDATE burn_alarms
		SET cleared_at=$1,cleared_by=$2,version=version+1
		WHERE id=$3 AND batch_id=$4 AND plant_id=$5 AND version=$6 AND cleared_at IS NULL`, dbNow, actor.UserID, alarmID, batchID, batch.PlantID, version)
	if err != nil {
		return Alarm{}, fmt.Errorf("update burn alarm: %w", contextDatabaseError(ctx, err))
	}
	if err = requireOneRow(result, ErrAlarmVersionConflict); err != nil {
		return Alarm{}, err
	}
	if err = insertBurnEvent(ctx, tx, batch.PlantID, batchID, "alarm_cleared", actor.UserID, dbNow, map[string]any{
		"alarm_id": alarm.ID,
		"code":     alarm.Code,
	}); err != nil {
		return Alarm{}, err
	}
	if err = tx.Commit(); err != nil {
		return Alarm{}, fmt.Errorf("commit cleared burn alarm: %w", contextDatabaseError(ctx, err))
	}
	return cleared, nil
}

func (r Repository) completeSafely(ctx context.Context, batchID, version int64, actor Actor) (Batch, error) {
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return Batch{}, err
	}
	defer tx.Rollback()

	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return Batch{}, fmt.Errorf("complete burn batch: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actor); err != nil {
		return Batch{}, fmt.Errorf("complete burn batch: %w", err)
	}
	dbNow, err := databaseNow(ctx, tx)
	if err != nil {
		return Batch{}, fmt.Errorf("complete burn batch: %w", err)
	}
	if err = requireBatchVersion(batch.Batch, version); err != nil {
		return Batch{}, fmt.Errorf("complete burn batch: %w", err)
	}
	updated, err := Advance(batch.Batch, Completed, dbNow)
	if err != nil {
		return Batch{}, fmt.Errorf("complete burn batch: %w: %v", ErrBatchStateConflict, err)
	}
	var alarmCode string
	err = tx.QueryRowContext(ctx, `
		SELECT code FROM burn_alarms
		WHERE batch_id=$1 AND plant_id=$2 AND level='critical' AND cleared_at IS NULL
		ORDER BY raised_at,id LIMIT 1 FOR SHARE`, batchID, batch.PlantID).Scan(&alarmCode)
	err = contextDatabaseError(ctx, err)
	if err == nil {
		return Batch{}, fmt.Errorf("complete burn batch with critical alarm %s: %w", alarmCode, ErrCriticalAlarmActive)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Batch{}, fmt.Errorf("check critical burn alarms: %w", err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE incineration_batches
		SET status='completed',completed_at=$1,version=version+1
		WHERE id=$2 AND plant_id=$3 AND version=$4 AND status='cooling'`, dbNow, batchID, batch.PlantID, version)
	if err != nil {
		return Batch{}, fmt.Errorf("complete burn batch: %w", contextDatabaseError(ctx, err))
	}
	if err = requireOneRow(result, ErrBatchVersionConflict); err != nil {
		return Batch{}, err
	}
	if err = insertBurnEvent(ctx, tx, batch.PlantID, batchID, "completed", actor.UserID, dbNow, map[string]any{"previous_status": batch.Status}); err != nil {
		return Batch{}, err
	}
	if err = tx.Commit(); err != nil {
		return Batch{}, fmt.Errorf("commit burn completion: %w", contextDatabaseError(ctx, err))
	}
	return updated, nil
}

func (r Repository) abortWithRecovery(ctx context.Context, batchID, version int64, actor Actor, reason string) (Batch, RecoveryJob, error) {
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	defer tx.Rollback()

	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actor); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: %w", err)
	}
	dbNow, err := databaseNow(ctx, tx)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: %w", err)
	}
	if err = requireBatchVersion(batch.Batch, version); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: %w", err)
	}
	updated, err := Advance(batch.Batch, Aborted, dbNow)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("abort burn batch: %w: %v", ErrBatchStateConflict, err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE incineration_batches
		SET status='aborted',version=version+1
		WHERE id=$1 AND plant_id=$2 AND version=$3 AND status=$4`, batchID, batch.PlantID, version, batch.Status)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("persist burn abort: %w", contextDatabaseError(ctx, err))
	}
	if err = requireOneRow(result, ErrBatchVersionConflict); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	requestedBy := actor.UserID
	job := RecoveryJob{BatchID: batchID, BatchVersion: updated.Version, Status: RecoveryPending, Reason: reason, RequestedBy: &requestedBy, Version: 1, CreatedAt: dbNow}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO burn_recovery_jobs(plant_id,batch_id,status,reason,requested_by,created_at)
		VALUES($1,$2,'pending',$3,$4,$5)
		RETURNING id`, batch.PlantID, batchID, reason, actor.UserID, dbNow).Scan(&job.ID)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("create burn recovery job: %w", contextDatabaseError(ctx, err))
	}
	if err = insertBurnEvent(ctx, tx, batch.PlantID, batchID, "aborted", actor.UserID, dbNow, map[string]any{"previous_status": batch.Status, "reason": reason, "recovery_job_id": job.ID}); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	if err = insertRecoveryEvent(ctx, tx, batch.PlantID, job.ID, batchID, "requested", "none", string(RecoveryPending), actor.UserID, dbNow, map[string]any{"reason": reason}); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	if err = tx.Commit(); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("commit burn abort: %w", contextDatabaseError(ctx, err))
	}
	return updated, job, nil
}

func (r Repository) claimRecovery(ctx context.Context, jobID, version int64, actor Actor, tokenDigest []byte, leaseFor time.Duration) (RecoveryJob, error) {
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return RecoveryJob{}, err
	}
	defer tx.Rollback()

	batch, err := lockBatchForRecovery(ctx, tx, jobID)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actor); err != nil {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery: %w", err)
	}
	job, err := lockRecoveryJob(ctx, tx, jobID)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("claim burn recovery: %w", err)
	}
	if job.BatchID != batch.ID || job.PlantID != batch.PlantID || batch.Status != Aborted {
		return RecoveryJob{}, fmt.Errorf("claim recovery aggregate changed: %w", ErrRecoveryConflict)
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
		SET status='in_progress',assigned_to=$1,lease_token_digest=$2,lease_until=$3,version=version+1
		WHERE id=$4 AND batch_id=$5 AND plant_id=$6 AND version=$7
		  AND (status='pending' OR (status='in_progress' AND lease_until <= $8))`, actor.UserID, tokenDigest, leaseUntil, jobID, batch.ID, batch.PlantID, version, dbNow)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("persist burn recovery claim: %w", contextDatabaseError(ctx, err))
	}
	if err = requireOneRow(result, ErrRecoveryConflict); err != nil {
		return RecoveryJob{}, err
	}
	job.Status = RecoveryInProgress
	job.AssignedTo = &actor.UserID
	job.LeaseUntil = &leaseUntil
	job.Version++
	if err = insertRecoveryEvent(ctx, tx, batch.PlantID, job.ID, job.BatchID, "claimed", string(previousStatus), string(RecoveryInProgress), actor.UserID, dbNow, map[string]any{"lease_until": leaseUntil}); err != nil {
		return RecoveryJob{}, err
	}
	if err = tx.Commit(); err != nil {
		return RecoveryJob{}, fmt.Errorf("commit burn recovery claim: %w", contextDatabaseError(ctx, err))
	}
	return job.RecoveryJob, nil
}

// claimNextRecovery discovers pending or expired recovery work after a process
// restart. The candidate query locks the batch first; actor and job locks then
// follow the same order as the explicit claim path.
func (r Repository) claimNextRecovery(ctx context.Context, actor Actor, tokenDigest []byte, leaseFor time.Duration) (RecoveryJob, error) {
	if err := actor.validate(); err != nil {
		return RecoveryJob{}, err
	}
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return RecoveryJob{}, err
	}
	defer tx.Rollback()
	var batchID, jobID int64
	err = tx.QueryRowContext(ctx, `
		SELECT b.id, j.id
		FROM burn_recovery_jobs j
		JOIN incineration_batches b ON b.id = j.batch_id AND b.plant_id = j.plant_id
		WHERE b.plant_id = $1
		  AND b.status = 'aborted'
		  AND (j.status = 'pending' OR (j.status = 'in_progress' AND j.lease_until <= clock_timestamp()))
		ORDER BY j.created_at, j.id
		LIMIT 1
		FOR UPDATE OF b SKIP LOCKED`, actor.PlantID).Scan(&batchID, &jobID)
	err = contextDatabaseError(ctx, err)
	if errors.Is(err, sql.ErrNoRows) {
		return RecoveryJob{}, ErrRecoveryNotFound
	}
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("find next burn recovery: %w", err)
	}
	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("claim next burn recovery: %w", err)
	}
	if err := requireActorForBatch(ctx, tx, batch.PlantID, actor); err != nil {
		return RecoveryJob{}, fmt.Errorf("claim next burn recovery: %w", err)
	}
	job, err := lockRecoveryJob(ctx, tx, jobID)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("claim next burn recovery: %w", err)
	}
	if job.BatchID != batch.ID || job.PlantID != batch.PlantID {
		return RecoveryJob{}, fmt.Errorf("claim next recovery aggregate changed: %w", ErrRecoveryConflict)
	}
	dbNow, err := databaseNow(ctx, tx)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("claim next burn recovery: %w", err)
	}
	claimable := job.Status == RecoveryPending || (job.Status == RecoveryInProgress && job.LeaseUntil != nil && !job.LeaseUntil.After(dbNow))
	if !claimable {
		return RecoveryJob{}, fmt.Errorf("claim next burn recovery: %w", ErrRecoveryConflict)
	}
	previousStatus := job.Status
	leaseUntil := dbNow.Add(leaseFor)
	result, err := tx.ExecContext(ctx, `
		UPDATE burn_recovery_jobs
		SET status='in_progress',assigned_to=$1,lease_token_digest=$2,lease_until=$3,version=version+1
		WHERE id=$4 AND batch_id=$5 AND plant_id=$6 AND version=$7
		  AND (status='pending' OR (status='in_progress' AND lease_until <= $8))`, actor.UserID, tokenDigest, leaseUntil, jobID, batch.ID, batch.PlantID, job.Version, dbNow)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("persist next burn recovery claim: %w", contextDatabaseError(ctx, err))
	}
	if err := requireOneRow(result, ErrRecoveryConflict); err != nil {
		return RecoveryJob{}, err
	}
	job.Status = RecoveryInProgress
	job.AssignedTo = &actor.UserID
	job.LeaseUntil = &leaseUntil
	job.Version++
	if err := insertRecoveryEvent(ctx, tx, batch.PlantID, job.ID, job.BatchID, "claimed", string(previousStatus), string(RecoveryInProgress), actor.UserID, dbNow, map[string]any{"lease_until": leaseUntil}); err != nil {
		return RecoveryJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return RecoveryJob{}, fmt.Errorf("commit next burn recovery claim: %w", contextDatabaseError(ctx, err))
	}
	return job.RecoveryJob, nil
}

func (r Repository) renewRecovery(ctx context.Context, jobID, version int64, actor Actor, tokenDigest []byte, leaseFor time.Duration) (RecoveryJob, error) {
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return RecoveryJob{}, err
	}
	defer tx.Rollback()

	batch, err := lockBatchForRecovery(ctx, tx, jobID)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("renew burn recovery: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actor); err != nil {
		return RecoveryJob{}, fmt.Errorf("renew burn recovery: %w", err)
	}
	job, err := lockRecoveryJob(ctx, tx, jobID)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("renew burn recovery: %w", err)
	}
	if job.BatchID != batch.ID || job.PlantID != batch.PlantID || job.Version != version || job.Status != RecoveryInProgress {
		return RecoveryJob{}, fmt.Errorf("renew burn recovery: %w", ErrRecoveryConflict)
	}
	if job.AssignedTo == nil || *job.AssignedTo != actor.UserID || !sameDigest(job.LeaseTokenDigest, tokenDigest) {
		return RecoveryJob{}, fmt.Errorf("renew burn recovery: %w", ErrRecoveryLeaseMismatch)
	}
	dbNow, err := databaseNow(ctx, tx)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("renew burn recovery: %w", err)
	}
	if job.LeaseUntil == nil || !job.LeaseUntil.After(dbNow) {
		return RecoveryJob{}, fmt.Errorf("renew burn recovery: %w", ErrRecoveryLeaseExpired)
	}
	leaseUntil := dbNow.Add(leaseFor)
	result, err := tx.ExecContext(ctx, `
		UPDATE burn_recovery_jobs
		SET lease_until=$1,version=version+1
		WHERE id=$2 AND batch_id=$3 AND plant_id=$4 AND version=$5 AND status='in_progress'
		  AND assigned_to=$6 AND lease_token_digest=$7 AND lease_until > $8`, leaseUntil, jobID, batch.ID, batch.PlantID, version, actor.UserID, tokenDigest, dbNow)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("persist burn recovery renewal: %w", contextDatabaseError(ctx, err))
	}
	if err = requireOneRow(result, ErrRecoveryConflict); err != nil {
		return RecoveryJob{}, err
	}
	job.LeaseUntil = &leaseUntil
	job.Version++
	if err = insertRecoveryEvent(ctx, tx, batch.PlantID, job.ID, job.BatchID, "renewed", string(RecoveryInProgress), string(RecoveryInProgress), actor.UserID, dbNow, map[string]any{"lease_until": leaseUntil}); err != nil {
		return RecoveryJob{}, err
	}
	if err = tx.Commit(); err != nil {
		return RecoveryJob{}, fmt.Errorf("commit burn recovery renewal: %w", contextDatabaseError(ctx, err))
	}
	return job.RecoveryJob, nil
}

func (r Repository) releaseRecovery(ctx context.Context, jobID, version int64, actor Actor, tokenDigest []byte) (RecoveryJob, error) {
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return RecoveryJob{}, err
	}
	defer tx.Rollback()

	batch, err := lockBatchForRecovery(ctx, tx, jobID)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("release burn recovery: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actor); err != nil {
		return RecoveryJob{}, fmt.Errorf("release burn recovery: %w", err)
	}
	job, err := lockRecoveryJob(ctx, tx, jobID)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("release burn recovery: %w", err)
	}
	if job.BatchID != batch.ID || job.PlantID != batch.PlantID || job.Version != version || job.Status != RecoveryInProgress {
		return RecoveryJob{}, fmt.Errorf("release burn recovery: %w", ErrRecoveryConflict)
	}
	if job.AssignedTo == nil || *job.AssignedTo != actor.UserID || !sameDigest(job.LeaseTokenDigest, tokenDigest) {
		return RecoveryJob{}, fmt.Errorf("release burn recovery: %w", ErrRecoveryLeaseMismatch)
	}
	dbNow, err := databaseNow(ctx, tx)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("release burn recovery: %w", err)
	}
	if job.LeaseUntil == nil || !job.LeaseUntil.After(dbNow) {
		return RecoveryJob{}, fmt.Errorf("release burn recovery: %w", ErrRecoveryLeaseExpired)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE burn_recovery_jobs
		SET status='pending',assigned_to=NULL,lease_token_digest=NULL,lease_until=NULL,version=version+1
		WHERE id=$1 AND batch_id=$2 AND plant_id=$3 AND version=$4 AND status='in_progress'
		  AND assigned_to=$5 AND lease_token_digest=$6 AND lease_until > $7`, jobID, batch.ID, batch.PlantID, version, actor.UserID, tokenDigest, dbNow)
	if err != nil {
		return RecoveryJob{}, fmt.Errorf("persist burn recovery release: %w", contextDatabaseError(ctx, err))
	}
	if err = requireOneRow(result, ErrRecoveryConflict); err != nil {
		return RecoveryJob{}, err
	}
	job.Status = RecoveryPending
	job.AssignedTo = nil
	job.LeaseUntil = nil
	job.Version++
	if err = insertRecoveryEvent(ctx, tx, batch.PlantID, job.ID, job.BatchID, "released", string(RecoveryInProgress), string(RecoveryPending), actor.UserID, dbNow, map[string]any{}); err != nil {
		return RecoveryJob{}, err
	}
	if err = tx.Commit(); err != nil {
		return RecoveryJob{}, fmt.Errorf("commit burn recovery release: %w", contextDatabaseError(ctx, err))
	}
	return job.RecoveryJob, nil
}

func (r Repository) resumeRecoveredBatch(ctx context.Context, batchID, batchVersion, jobID, jobVersion int64, actor Actor, tokenDigest []byte) (Batch, RecoveryJob, error) {
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	defer tx.Rollback()

	batch, err := lockBatch(ctx, tx, batchID)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", err)
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actor); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", err)
	}
	job, err := lockRecoveryJob(ctx, tx, jobID)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", err)
	}
	dbNow, err := databaseNow(ctx, tx)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", err)
	}
	if err = requireBatchVersion(batch.Batch, batchVersion); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", err)
	}
	if batch.Status != Aborted {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume batch in %s: %w", batch.Status, ErrBatchStateConflict)
	}
	if job.BatchID != batchID || job.PlantID != batch.PlantID || job.Version != jobVersion || job.Status != RecoveryInProgress {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume with recovery job %d status %s version %d: %w", job.ID, job.Status, job.Version, ErrRecoveryConflict)
	}
	if job.AssignedTo == nil || *job.AssignedTo != actor.UserID || !sameDigest(job.LeaseTokenDigest, tokenDigest) {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", ErrRecoveryLeaseMismatch)
	}
	if job.LeaseUntil == nil || !job.LeaseUntil.After(dbNow) {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch: %w", ErrRecoveryLeaseExpired)
	}
	var alarmCode string
	err = tx.QueryRowContext(ctx, `
		SELECT code FROM burn_alarms
		WHERE batch_id=$1 AND plant_id=$2 AND level='critical' AND cleared_at IS NULL
		ORDER BY raised_at,id LIMIT 1 FOR SHARE`, batchID, batch.PlantID).Scan(&alarmCode)
	err = contextDatabaseError(ctx, err)
	if err == nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("resume burn batch with critical alarm %s: %w", alarmCode, ErrCriticalAlarmActive)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Batch{}, RecoveryJob{}, fmt.Errorf("check recovery alarms: %w", err)
	}
	batchResult, err := tx.ExecContext(ctx, `
		UPDATE incineration_batches
		SET status='queued',started_at=NULL,completed_at=NULL,version=version+1
		WHERE id=$1 AND plant_id=$2 AND version=$3 AND status='aborted'`, batchID, batch.PlantID, batchVersion)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("persist resumed burn batch: %w", contextDatabaseError(ctx, err))
	}
	if err = requireOneRow(batchResult, ErrBatchVersionConflict); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	jobResult, err := tx.ExecContext(ctx, `
		UPDATE burn_recovery_jobs
		SET status='completed',assigned_to=NULL,lease_token_digest=NULL,lease_until=NULL,completed_at=$1,version=version+1
		WHERE id=$2 AND batch_id=$3 AND plant_id=$4 AND version=$5 AND status='in_progress'
		  AND assigned_to=$6 AND lease_token_digest=$7 AND lease_until > $8`, dbNow, jobID, batchID, batch.PlantID, jobVersion, actor.UserID, tokenDigest, dbNow)
	if err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("complete burn recovery job: %w", contextDatabaseError(ctx, err))
	}
	if err = requireOneRow(jobResult, ErrRecoveryConflict); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	updatedBatch := batch.Batch
	updatedBatch.Status = Queued
	updatedBatch.Version++
	updatedBatch.StartedAt = nil
	updatedBatch.CompletedAt = nil
	updatedJob := job.RecoveryJob
	updatedJob.BatchVersion = batch.Version + 1
	updatedJob.Status = RecoveryCompleted
	updatedJob.AssignedTo = nil
	updatedJob.LeaseUntil = nil
	updatedJob.CompletedAt = &dbNow
	updatedJob.Version++
	if err = insertBurnEvent(ctx, tx, batch.PlantID, batchID, "recovered", actor.UserID, dbNow, map[string]any{"previous_status": batch.Status, "recovery_job_id": job.ID}); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	if err = insertRecoveryEvent(ctx, tx, batch.PlantID, job.ID, batchID, "completed", string(RecoveryInProgress), string(RecoveryCompleted), actor.UserID, dbNow, map[string]any{"resulting_batch_status": Queued}); err != nil {
		return Batch{}, RecoveryJob{}, err
	}
	if err = tx.Commit(); err != nil {
		return Batch{}, RecoveryJob{}, fmt.Errorf("commit burn recovery: %w", contextDatabaseError(ctx, err))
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
		return nil, fmt.Errorf("begin burn lifecycle transaction: %w", contextDatabaseError(ctx, err))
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
	err = contextDatabaseError(ctx, err)
	if errors.Is(err, sql.ErrNoRows) {
		return lockedBatch{}, ErrBatchNotFound
	}
	if err != nil {
		return lockedBatch{}, err
	}
	return batch, nil
}

func lockBatchForRead(ctx context.Context, tx *sql.Tx, batchID int64) (lockedBatch, error) {
	var batch lockedBatch
	err := tx.QueryRowContext(ctx, `
		SELECT id,plant_id,status,version,started_at,completed_at
		FROM incineration_batches WHERE id=$1 FOR SHARE`, batchID).
		Scan(&batch.ID, &batch.PlantID, &batch.Status, &batch.Version, &batch.StartedAt, &batch.CompletedAt)
	err = contextDatabaseError(ctx, err)
	if errors.Is(err, sql.ErrNoRows) {
		return lockedBatch{}, ErrBatchNotFound
	}
	if err != nil {
		return lockedBatch{}, err
	}
	return batch, nil
}

func lockBatchForRecovery(ctx context.Context, tx *sql.Tx, jobID int64) (lockedBatch, error) {
	var batch lockedBatch
	err := tx.QueryRowContext(ctx, `
		SELECT b.id,b.plant_id,b.status,b.version,b.started_at,b.completed_at
		FROM incineration_batches b
		JOIN burn_recovery_jobs j ON j.batch_id=b.id AND j.plant_id=b.plant_id
		WHERE j.id=$1
		FOR UPDATE OF b`, jobID).
		Scan(&batch.ID, &batch.PlantID, &batch.Status, &batch.Version, &batch.StartedAt, &batch.CompletedAt)
	err = contextDatabaseError(ctx, err)
	if errors.Is(err, sql.ErrNoRows) {
		return lockedBatch{}, ErrRecoveryNotFound
	}
	if err != nil {
		return lockedBatch{}, err
	}
	return batch, nil
}

func requireActorForBatch(ctx context.Context, tx *sql.Tx, plantID int64, actor Actor) error {
	if err := actor.validate(); err != nil {
		return err
	}
	var persistedPlantID int64
	var persistedRole ActorRole
	var active bool
	err := tx.QueryRowContext(ctx, `
		SELECT plant_id,role,active FROM users WHERE id=$1 FOR SHARE`, actor.UserID).
		Scan(&persistedPlantID, &persistedRole, &active)
	err = contextDatabaseError(ctx, err)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrActorForbidden
	}
	if err != nil {
		return fmt.Errorf("lock burn actor: %w", err)
	}
	if !active || plantID != actor.PlantID || persistedPlantID != actor.PlantID || persistedRole != actor.Role {
		return ErrActorForbidden
	}
	return nil
}

func databaseNow(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return time.Time{}, fmt.Errorf("read database clock: %w", contextDatabaseError(ctx, err))
	}
	return now, nil
}

func lockAlarm(ctx context.Context, tx *sql.Tx, batchID, alarmID int64) (Alarm, int64, error) {
	var alarm Alarm
	var plantID int64
	err := tx.QueryRowContext(ctx, `
		SELECT id,plant_id,batch_id,code,level,message,raised_at,raised_by,cleared_at,cleared_by,version
		FROM burn_alarms WHERE id=$1 AND batch_id=$2 FOR UPDATE`, alarmID, batchID).
		Scan(&alarm.ID, &plantID, &alarm.BatchID, &alarm.Code, &alarm.Level, &alarm.Message, &alarm.RaisedAt, &alarm.RaisedBy, &alarm.ClearedAt, &alarm.ClearedBy, &alarm.Version)
	err = contextDatabaseError(ctx, err)
	if errors.Is(err, sql.ErrNoRows) {
		return Alarm{}, 0, ErrAlarmNotFound
	}
	if err != nil {
		return Alarm{}, 0, err
	}
	return alarm, plantID, nil
}

type lockedRecoveryJob struct {
	RecoveryJob
	PlantID          int64
	LeaseTokenDigest []byte
}

func lockRecoveryJob(ctx context.Context, tx *sql.Tx, jobID int64) (lockedRecoveryJob, error) {
	var job lockedRecoveryJob
	err := tx.QueryRowContext(ctx, `
		SELECT j.id,j.plant_id,j.batch_id,b.version,j.status,j.reason,j.requested_by,j.assigned_to,j.lease_token_digest,j.lease_until,j.version,j.created_at,j.completed_at
		FROM burn_recovery_jobs j
		JOIN incineration_batches b ON b.id=j.batch_id AND b.plant_id=j.plant_id
		WHERE j.id=$1 FOR UPDATE OF j`, jobID).
		Scan(&job.ID, &job.PlantID, &job.BatchID, &job.BatchVersion, &job.Status, &job.Reason, &job.RequestedBy, &job.AssignedTo, &job.LeaseTokenDigest, &job.LeaseUntil, &job.Version, &job.CreatedAt, &job.CompletedAt)
	err = contextDatabaseError(ctx, err)
	if errors.Is(err, sql.ErrNoRows) {
		return lockedRecoveryJob{}, ErrRecoveryNotFound
	}
	if err != nil {
		return lockedRecoveryJob{}, err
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

func sameDigest(left, right []byte) bool {
	return len(left) == sha256DigestBytes && len(right) == sha256DigestBytes && subtle.ConstantTimeCompare(left, right) == 1
}

const sha256DigestBytes = 32

func contextDatabaseError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return errors.Join(contextErr, err)
	}
	return err
}

func insertBurnEvent(ctx context.Context, tx *sql.Tx, plantID, batchID int64, eventType string, actorID int64, at time.Time, details map[string]any) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("encode burn event: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO burn_events(plant_id,batch_id,event_type,payload,occurred_at,actor_id)
		VALUES($1,$2,$3,$4,$5,$6)`, plantID, batchID, eventType, payload, at, actorID); err != nil {
		return fmt.Errorf("insert burn event: %w", contextDatabaseError(ctx, err))
	}
	return nil
}

func insertRecoveryEvent(ctx context.Context, tx *sql.Tx, plantID, jobID, batchID int64, eventType, from, to string, actorID int64, at time.Time, details map[string]any) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("encode burn recovery event: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO burn_recovery_events(plant_id,recovery_job_id,batch_id,event_type,from_status,to_status,actor_id,details,occurred_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, plantID, jobID, batchID, eventType, from, to, actorID, payload, at); err != nil {
		return fmt.Errorf("insert burn recovery event: %w", contextDatabaseError(ctx, err))
	}
	return nil
}
