package maintenance

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vance1852/gofire/internal/audit"
)

const (
	DefaultEscalationLease = time.Minute
	MaxEscalationLease     = 30 * time.Minute
	DefaultEscalationTries = 5
	escalationTokenBytes   = 32
)

type EscalationWorker struct {
	repository Repository
	plantID    int64
	owner      string
	lease      time.Duration
	maxTries   int
}

func NewEscalationWorker(repository Repository, plantID int64, owner string, lease time.Duration, maxTries int) (*EscalationWorker, error) {
	owner = strings.TrimSpace(owner)
	if repository.DB == nil {
		return nil, ErrRepositoryUnavailable
	}
	if plantID <= 0 || len(owner) < 1 || len(owner) > 128 {
		return nil, fmt.Errorf("%w: escalation worker owner is invalid", ErrInvalidInput)
	}
	if lease == 0 {
		lease = DefaultEscalationLease
	}
	if lease < time.Second || lease > MaxEscalationLease {
		return nil, fmt.Errorf("%w: escalation lease must be between one second and %s", ErrInvalidInput, MaxEscalationLease)
	}
	if maxTries == 0 {
		maxTries = DefaultEscalationTries
	}
	if maxTries < 1 || maxTries > 100 {
		return nil, fmt.Errorf("%w: escalation attempts must be between 1 and 100", ErrInvalidInput)
	}
	return &EscalationWorker{repository: repository, plantID: plantID, owner: owner, lease: lease, maxTries: maxTries}, nil
}

func (w *EscalationWorker) Claim(ctx context.Context) (EscalationLease, bool, error) {
	if err := w.ready(ctx); err != nil {
		return EscalationLease{}, false, err
	}
	token, digest, err := newEscalationToken()
	if err != nil {
		return EscalationLease{}, false, fmt.Errorf("generate maintenance escalation lease: %w", err)
	}
	job, found, err := w.repository.claimEscalation(ctx, w.plantID, w.owner, digest, w.lease, w.maxTries)
	if err != nil {
		return EscalationLease{}, false, fmt.Errorf("claim maintenance escalation: %w", err)
	}
	if !found {
		return EscalationLease{}, false, nil
	}
	return EscalationLease{Job: job, Token: token}, true, nil
}

func (w *EscalationWorker) Renew(ctx context.Context, lease EscalationLease) (EscalationLease, error) {
	if err := w.ready(ctx); err != nil {
		return EscalationLease{}, err
	}
	digest, err := escalationTokenDigest(lease.Token)
	if err != nil {
		return EscalationLease{}, err
	}
	job, err := w.repository.renewEscalation(ctx, w.plantID, lease.Job.ID, lease.Job.Version, w.owner, digest, w.lease)
	if err != nil {
		return EscalationLease{}, fmt.Errorf("renew maintenance escalation: %w", err)
	}
	return EscalationLease{Job: job, Token: lease.Token}, nil
}

func (w *EscalationWorker) Release(ctx context.Context, lease EscalationLease) (EscalationJob, error) {
	if err := w.ready(ctx); err != nil {
		return EscalationJob{}, err
	}
	digest, err := escalationTokenDigest(lease.Token)
	if err != nil {
		return EscalationJob{}, err
	}
	job, err := w.repository.releaseEscalation(ctx, w.plantID, lease.Job.ID, lease.Job.Version, w.owner, digest)
	if err != nil {
		return EscalationJob{}, fmt.Errorf("release maintenance escalation: %w", err)
	}
	return job, nil
}

func (w *EscalationWorker) Escalate(ctx context.Context, lease EscalationLease) (WorkOrder, EscalationJob, error) {
	if err := w.ready(ctx); err != nil {
		return WorkOrder{}, EscalationJob{}, err
	}
	digest, err := escalationTokenDigest(lease.Token)
	if err != nil {
		return WorkOrder{}, EscalationJob{}, err
	}
	order, job, err := w.repository.applyEscalation(ctx, w.plantID, lease.Job.ID, lease.Job.Version, w.owner, digest)
	if err != nil {
		return WorkOrder{}, EscalationJob{}, fmt.Errorf("apply maintenance escalation: %w", err)
	}
	return order, job, nil
}

func (w *EscalationWorker) Fail(ctx context.Context, lease EscalationLease, cause error, retryAfter time.Duration) (EscalationJob, error) {
	if err := w.ready(ctx); err != nil {
		return EscalationJob{}, err
	}
	if cause == nil {
		return EscalationJob{}, fmt.Errorf("%w: escalation failure cause is required", ErrInvalidInput)
	}
	if retryAfter < 0 || retryAfter > 24*time.Hour {
		return EscalationJob{}, fmt.Errorf("%w: escalation retry delay is invalid", ErrInvalidInput)
	}
	digest, err := escalationTokenDigest(lease.Token)
	if err != nil {
		return EscalationJob{}, err
	}
	message := cause.Error()
	if len(message) > 500 {
		message = message[:500]
	}
	job, err := w.repository.failEscalation(ctx, w.plantID, lease.Job.ID, lease.Job.Version, w.owner, digest, message, retryAfter, w.maxTries)
	if err != nil {
		return EscalationJob{}, fmt.Errorf("fail maintenance escalation: %w", err)
	}
	return job, nil
}

func (w *EscalationWorker) ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w == nil || w.repository.DB == nil || w.plantID <= 0 || w.owner == "" {
		return ErrRepositoryUnavailable
	}
	return nil
}

func (r Repository) claimEscalation(ctx context.Context, plantID int64, owner string, digest []byte, lease time.Duration, maxTries int) (EscalationJob, bool, error) {
	for {
		job, found, retired, err := r.claimEscalationOnce(ctx, plantID, owner, digest, lease, maxTries)
		if err != nil || !retired {
			return job, found, err
		}
	}
}

func (r Repository) claimEscalationOnce(ctx context.Context, plantID int64, owner string, digest []byte, lease time.Duration, maxTries int) (EscalationJob, bool, bool, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return EscalationJob{}, false, false, err
	}
	defer tx.Rollback()
	var jobID int64
	var attempts int
	err = tx.QueryRowContext(ctx, `
		SELECT job.id,job.attempts
		FROM maintenance_escalation_jobs job
		JOIN maintenance_work_orders work_order
		  ON work_order.id=job.work_order_id AND work_order.plant_id=job.plant_id
		WHERE ((job.status IN ('queued','retryable') AND job.available_at<=clock_timestamp())
		    OR (job.status='leased' AND job.lease_until<=clock_timestamp()))
		  AND job.plant_id=$1
		  AND work_order.status NOT IN ('completed','cancelled')
		  AND work_order.due_at IS NOT NULL AND work_order.due_at<=clock_timestamp()
		ORDER BY job.available_at,job.id
		FOR UPDATE OF job SKIP LOCKED
		LIMIT 1`, plantID).Scan(&jobID, &attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return EscalationJob{}, false, false, nil
	}
	if err != nil {
		return EscalationJob{}, false, false, databaseError(ctx, "lock due maintenance escalation", err)
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return EscalationJob{}, false, false, err
	}
	if attempts >= maxTries {
		job, err := scanEscalationJob(tx.QueryRowContext(ctx, `
			UPDATE maintenance_escalation_jobs
			SET status='failed',lease_owner=NULL,lease_token_digest=NULL,lease_until=NULL,
				last_error='lease attempts exhausted after worker interruption',
				completed_at=$1,updated_at=$1,version=version+1
			WHERE id=$2
			RETURNING `+escalationJobColumns, now, jobID))
		if err != nil {
			return EscalationJob{}, false, false, databaseError(ctx, "retire exhausted maintenance escalation", err)
		}
		if err = appendWorkerAudit(ctx, tx, job, "exhausted", map[string]any{
			"attempts": attempts, "max_attempts": maxTries,
		}); err != nil {
			return EscalationJob{}, false, false, err
		}
		if err = tx.Commit(); err != nil {
			return EscalationJob{}, false, false, databaseError(ctx, "commit exhausted maintenance escalation", err)
		}
		return EscalationJob{}, false, true, nil
	}
	job, err := scanEscalationJob(tx.QueryRowContext(ctx, `
		UPDATE maintenance_escalation_jobs
		SET status='leased',attempts=attempts+1,lease_owner=$1,lease_token_digest=$2,
			lease_until=$3,updated_at=$4,version=version+1,last_error=NULL
		WHERE id=$5
		RETURNING `+escalationJobColumns,
		owner, digest, now.Add(lease), now, jobID))
	if err != nil {
		return EscalationJob{}, false, false, databaseError(ctx, "lease maintenance escalation", err)
	}
	if err = appendWorkerAudit(ctx, tx, job, "claim", map[string]any{
		"owner": owner, "attempt": job.Attempts, "lease_until": job.LeaseUntil,
	}); err != nil {
		return EscalationJob{}, false, false, err
	}
	if err = tx.Commit(); err != nil {
		return EscalationJob{}, false, false, databaseError(ctx, "commit maintenance escalation claim", err)
	}
	return job, true, false, nil
}

func (r Repository) renewEscalation(ctx context.Context, plantID, jobID, expectedVersion int64, owner string, digest []byte, lease time.Duration) (EscalationJob, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return EscalationJob{}, err
	}
	defer tx.Rollback()
	job, storedDigest, err := lockEscalationJob(ctx, tx, jobID)
	if err != nil {
		return EscalationJob{}, err
	}
	if job.PlantID != plantID {
		return EscalationJob{}, ErrLeaseLost
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return EscalationJob{}, err
	}
	if err = validateLease(job, storedDigest, expectedVersion, owner, digest, now); err != nil {
		return EscalationJob{}, err
	}
	updated, err := scanEscalationJob(tx.QueryRowContext(ctx, `
		UPDATE maintenance_escalation_jobs
		SET lease_until=$1,updated_at=$2,version=version+1
		WHERE id=$3 AND version=$4
		RETURNING `+escalationJobColumns, now.Add(lease), now, job.ID, job.Version))
	if errors.Is(err, sql.ErrNoRows) {
		return EscalationJob{}, ErrLeaseLost
	}
	if err != nil {
		return EscalationJob{}, databaseError(ctx, "renew maintenance escalation lease", err)
	}
	if err = appendWorkerAudit(ctx, tx, updated, "renew", map[string]any{
		"owner": owner, "lease_until": updated.LeaseUntil,
	}); err != nil {
		return EscalationJob{}, err
	}
	if err = tx.Commit(); err != nil {
		return EscalationJob{}, databaseError(ctx, "commit maintenance escalation renewal", err)
	}
	return updated, nil
}

func (r Repository) releaseEscalation(ctx context.Context, plantID, jobID, expectedVersion int64, owner string, digest []byte) (EscalationJob, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return EscalationJob{}, err
	}
	defer tx.Rollback()
	job, storedDigest, err := lockEscalationJob(ctx, tx, jobID)
	if err != nil {
		return EscalationJob{}, err
	}
	if job.PlantID != plantID {
		return EscalationJob{}, ErrLeaseLost
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return EscalationJob{}, err
	}
	if err = validateLease(job, storedDigest, expectedVersion, owner, digest, now); err != nil {
		return EscalationJob{}, err
	}
	updated, err := scanEscalationJob(tx.QueryRowContext(ctx, `
		UPDATE maintenance_escalation_jobs
		SET status='retryable',available_at=$1,lease_owner=NULL,lease_token_digest=NULL,
			lease_until=NULL,updated_at=$1,version=version+1
		WHERE id=$2 AND version=$3
		RETURNING `+escalationJobColumns, now, job.ID, job.Version))
	if errors.Is(err, sql.ErrNoRows) {
		return EscalationJob{}, ErrLeaseLost
	}
	if err != nil {
		return EscalationJob{}, databaseError(ctx, "release maintenance escalation lease", err)
	}
	if err = appendWorkerAudit(ctx, tx, updated, "release", map[string]any{
		"owner": owner,
	}); err != nil {
		return EscalationJob{}, err
	}
	if err = tx.Commit(); err != nil {
		return EscalationJob{}, databaseError(ctx, "commit maintenance escalation release", err)
	}
	return updated, nil
}

func (r Repository) applyEscalation(ctx context.Context, plantID, jobID, expectedVersion int64, owner string, digest []byte) (WorkOrder, EscalationJob, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return WorkOrder{}, EscalationJob{}, err
	}
	defer tx.Rollback()
	var jobPlantID, workOrderID int64
	err = tx.QueryRowContext(ctx, `SELECT plant_id,work_order_id FROM maintenance_escalation_jobs WHERE id=$1 AND plant_id=$2`, jobID, plantID).Scan(&jobPlantID, &workOrderID)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, EscalationJob{}, ErrLeaseLost
	}
	if err != nil {
		return WorkOrder{}, EscalationJob{}, databaseError(ctx, "locate maintenance escalation", err)
	}
	order, err := lockWorkOrder(ctx, tx, jobPlantID, workOrderID)
	if err != nil {
		return WorkOrder{}, EscalationJob{}, err
	}
	job, storedDigest, err := lockEscalationJob(ctx, tx, jobID)
	if err != nil {
		return WorkOrder{}, EscalationJob{}, err
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return WorkOrder{}, EscalationJob{}, err
	}
	if err = validateLease(job, storedDigest, expectedVersion, owner, digest, now); err != nil {
		return WorkOrder{}, EscalationJob{}, err
	}
	if order.Status == Completed || order.Status == Cancelled || order.DueAt == nil || order.DueAt.After(now) {
		return WorkOrder{}, EscalationJob{}, fmt.Errorf("%w: work order %d is no longer overdue", ErrWorkOrderState, order.ID)
	}
	if order.EscalationLevel >= 4 {
		return WorkOrder{}, EscalationJob{}, fmt.Errorf("%w: work order %d reached maximum escalation", ErrWorkOrderState, order.ID)
	}
	updatedOrder, err := scanWorkOrder(tx.QueryRowContext(ctx, `
		UPDATE maintenance_work_orders
		SET escalation_level=escalation_level+1,version=version+1,updated_at=$1
		WHERE id=$2 AND plant_id=$3 AND version=$4
		RETURNING `+workOrderColumns, now, order.ID, order.PlantID, order.Version))
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, EscalationJob{}, ErrWorkOrderVersion
	}
	if err != nil {
		return WorkOrder{}, EscalationJob{}, databaseError(ctx, "escalate maintenance work order", err)
	}
	updatedJob, err := scanEscalationJob(tx.QueryRowContext(ctx, `
		UPDATE maintenance_escalation_jobs
		SET status='succeeded',lease_owner=NULL,lease_token_digest=NULL,lease_until=NULL,
			completed_at=$1,updated_at=$1,version=version+1
		WHERE id=$2 AND version=$3
		RETURNING `+escalationJobColumns, now, job.ID, job.Version))
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, EscalationJob{}, ErrLeaseLost
	}
	if err != nil {
		return WorkOrder{}, EscalationJob{}, databaseError(ctx, "complete maintenance escalation", err)
	}
	requestID := workerRequestID(job, "escalate")
	if err = appendWorkerEvent(ctx, tx, updatedOrder, requestID, "escalate", now, map[string]any{
		"job_id": job.ID, "attempt": job.Attempts, "level": updatedOrder.EscalationLevel,
	}); err != nil {
		return WorkOrder{}, EscalationJob{}, err
	}
	if err = appendWorkerAudit(ctx, tx, updatedJob, "succeed", map[string]any{
		"owner": owner, "work_order_version": updatedOrder.Version, "escalation_level": updatedOrder.EscalationLevel,
	}); err != nil {
		return WorkOrder{}, EscalationJob{}, err
	}
	if err = tx.Commit(); err != nil {
		return WorkOrder{}, EscalationJob{}, databaseError(ctx, "commit maintenance escalation", err)
	}
	return updatedOrder, updatedJob, nil
}

func (r Repository) failEscalation(ctx context.Context, plantID, jobID, expectedVersion int64, owner string, digest []byte, message string, retryAfter time.Duration, maxTries int) (EscalationJob, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return EscalationJob{}, err
	}
	defer tx.Rollback()
	job, storedDigest, err := lockEscalationJob(ctx, tx, jobID)
	if err != nil {
		return EscalationJob{}, err
	}
	if job.PlantID != plantID {
		return EscalationJob{}, ErrLeaseLost
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return EscalationJob{}, err
	}
	if err = validateLease(job, storedDigest, expectedVersion, owner, digest, now); err != nil {
		return EscalationJob{}, err
	}
	status := EscalationRetryable
	var completed any
	if job.Attempts >= maxTries {
		status = EscalationFailed
		completed = now
	}
	updated, err := scanEscalationJob(tx.QueryRowContext(ctx, `
		UPDATE maintenance_escalation_jobs
		SET status=$1,available_at=$2,lease_owner=NULL,lease_token_digest=NULL,lease_until=NULL,
			last_error=$3,completed_at=$4,updated_at=$5,version=version+1
		WHERE id=$6 AND version=$7
		RETURNING `+escalationJobColumns,
		status, now.Add(retryAfter), message, completed, now, job.ID, job.Version))
	if errors.Is(err, sql.ErrNoRows) {
		return EscalationJob{}, ErrLeaseLost
	}
	if err != nil {
		return EscalationJob{}, databaseError(ctx, "record maintenance escalation failure", err)
	}
	if err = appendWorkerAudit(ctx, tx, updated, "fail", map[string]any{
		"owner": owner, "error": message, "retry_after_seconds": retryAfter.Seconds(), "terminal": status == EscalationFailed,
	}); err != nil {
		return EscalationJob{}, err
	}
	if err = tx.Commit(); err != nil {
		return EscalationJob{}, databaseError(ctx, "commit maintenance escalation failure", err)
	}
	return updated, nil
}

func lockEscalationJob(ctx context.Context, tx *sql.Tx, id int64) (EscalationJob, []byte, error) {
	var job EscalationJob
	var leaseOwner, lastError sql.NullString
	var leaseUntil, completedAt sql.NullTime
	var digest []byte
	err := tx.QueryRowContext(ctx, `
		SELECT `+escalationJobColumns+`,lease_token_digest
		FROM maintenance_escalation_jobs WHERE id=$1 FOR UPDATE`, id).Scan(
		&job.ID, &job.PlantID, &job.WorkOrderID, &job.Status, &job.Attempts, &job.AvailableAt,
		&leaseOwner, &leaseUntil, &lastError, &job.Version, &completedAt, &digest,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return EscalationJob{}, nil, ErrLeaseLost
	}
	if err != nil {
		return EscalationJob{}, nil, databaseError(ctx, "lock maintenance escalation job", err)
	}
	populateEscalationPointers(&job, leaseOwner, leaseUntil, lastError, completedAt)
	return job, digest, nil
}

func validateLease(job EscalationJob, storedDigest []byte, expectedVersion int64, owner string, digest []byte, now time.Time) error {
	if job.Status != EscalationLeased || job.Version != expectedVersion || job.LeaseOwner == nil || *job.LeaseOwner != owner ||
		job.LeaseUntil == nil || !job.LeaseUntil.After(now) || !equalDigest(storedDigest, digest) {
		return fmt.Errorf("%w: job %d", ErrLeaseLost, job.ID)
	}
	return nil
}

func appendWorkerEvent(ctx context.Context, tx *sql.Tx, order WorkOrder, requestID, action string, at time.Time, details map[string]any) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("marshal maintenance worker event: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO maintenance_work_order_events(
			work_order_id,plant_id,from_status,to_status,owner_id,actor_id,request_id,action,details,occurred_at)
		VALUES($1,$2,$3,$3,$4,NULL,$5,$6,$7,$8)`,
		order.ID, order.PlantID, order.Status, order.OwnerID, requestID, action, payload, at)
	if err != nil {
		return databaseError(ctx, "append maintenance worker event", err)
	}
	return nil
}

func appendWorkerAudit(ctx context.Context, tx *sql.Tx, job EscalationJob, outcome string, details map[string]any) error {
	service := audit.Service{Repository: audit.Repository{DB: nil}}
	requestID := workerRequestID(job, outcome)
	objectID := strconv.FormatInt(job.ID, 10)
	action := "maintenance.escalation." + outcome
	var err error
	if outcome == "fail" || outcome == "exhausted" {
		err = service.FailureTx(ctx, tx, requestID, "maintenance_escalation_job", objectID, action, nil, details)
	} else {
		err = service.SuccessTx(ctx, tx, requestID, "maintenance_escalation_job", objectID, action, nil, details)
	}
	if err != nil {
		return databaseError(ctx, "append maintenance worker audit", err)
	}
	return nil
}

func workerRequestID(job EscalationJob, action string) string {
	return fmt.Sprintf("maintenance-escalation-%d-v%d-%s", job.ID, job.Version, action)
}

const escalationJobColumns = `
	id,plant_id,work_order_id,status,attempts,available_at,lease_owner,lease_until,
	last_error,version,completed_at`

func scanEscalationJob(scanner rowScanner) (EscalationJob, error) {
	var job EscalationJob
	var leaseOwner, lastError sql.NullString
	var leaseUntil, completedAt sql.NullTime
	err := scanner.Scan(
		&job.ID, &job.PlantID, &job.WorkOrderID, &job.Status, &job.Attempts, &job.AvailableAt,
		&leaseOwner, &leaseUntil, &lastError, &job.Version, &completedAt,
	)
	if err != nil {
		return EscalationJob{}, err
	}
	populateEscalationPointers(&job, leaseOwner, leaseUntil, lastError, completedAt)
	return job, nil
}

func populateEscalationPointers(job *EscalationJob, leaseOwner sql.NullString, leaseUntil sql.NullTime, lastError sql.NullString, completedAt sql.NullTime) {
	if leaseOwner.Valid {
		value := leaseOwner.String
		job.LeaseOwner = &value
	}
	if leaseUntil.Valid {
		value := leaseUntil.Time
		job.LeaseUntil = &value
	}
	if lastError.Valid {
		value := lastError.String
		job.LastError = &value
	}
	if completedAt.Valid {
		value := completedAt.Time
		job.CompletedAt = &value
	}
}

func newEscalationToken() (string, []byte, error) {
	raw := make([]byte, escalationTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	return token, sum[:], nil
}

func escalationTokenDigest(token string) ([]byte, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("%w: lease token is required", ErrLeaseLost)
	}
	sum := sha256.Sum256([]byte(token))
	return sum[:], nil
}

func equalDigest(left, right []byte) bool {
	return len(left) == sha256.Size && len(right) == sha256.Size && subtle.ConstantTimeCompare(left, right) == 1
}
