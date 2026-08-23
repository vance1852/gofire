package burn

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/platform"
	"os"
	"strings"
	"testing"
	"time"
)

func burnIntegrationDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("GOFIRE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("GOFIRE_TEST_DATABASE_URL is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err = db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err = platform.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}

type burnFixture struct {
	plantID    int64
	userID     int64
	contractID int64
	deliveryID int64
	batchID    int64
	version    int64
}

func (f burnFixture) actor() Actor {
	return Actor{UserID: f.userID, PlantID: f.plantID, Role: ActorOperator}
}

func newBurnService(t *testing.T, db *sql.DB, leaseTTL time.Duration) *Service {
	t.Helper()
	service, err := NewService(Repository{DB: db}, leaseTTL)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func newBurnFixture(t *testing.T, db *sql.DB, status Status) burnFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	var f burnFixture
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES($1,'Burn lifecycle integration') RETURNING id`, "BURN-"+suffix).Scan(&f.plantID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'operator','test') RETURNING id`, f.plantID, "burn-operator-"+suffix).Scan(&f.userID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_grams) VALUES($1,'Burn supplier',$2,1000000) RETURNING id`, f.plantID, "BURN-PERMIT-"+suffix).Scan(&f.contractID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_deliveries(contract_id,external_ref,status,declared_grams) VALUES($1,$2,'accepted',100000) RETURNING id`, f.contractID, "BURN-DELIVERY-"+suffix).Scan(&f.deliveryID); err != nil {
		t.Fatal(err)
	}
	startedAt := time.Date(2026, 8, 23, 2, 0, 0, 0, time.UTC)
	if err := db.QueryRowContext(ctx, `
		INSERT INTO incineration_batches(plant_id,delivery_id,furnace_no,status,started_at)
		VALUES($1,$2,'FURNACE-BURN',$3,$4) RETURNING id,version`, f.plantID, f.deliveryID, status, startedAt).
		Scan(&f.batchID, &f.version); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM incineration_batches WHERE id=$1`, f.batchID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_deliveries WHERE id=$1`, f.deliveryID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_contracts WHERE id=$1`, f.contractID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM users WHERE id=$1`, f.userID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM plants WHERE id=$1`, f.plantID)
	})
	return f
}

func newBurnActor(t *testing.T, db *sql.DB, plantID int64, role ActorRole, active bool) Actor {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	actor := Actor{PlantID: plantID, Role: role}
	username := fmt.Sprintf("burn-%s-%d", role, time.Now().UnixNano())
	if err := db.QueryRowContext(ctx, `
		INSERT INTO users(plant_id,username,role,password_hash,active)
		VALUES($1,$2,$3,'test',$4) RETURNING id`, plantID, username, role, active).Scan(&actor.UserID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM users WHERE id=$1`, actor.UserID)
	})
	return actor
}

func newBurnPlant(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var plantID int64
	code := fmt.Sprintf("BURN-ACTOR-%d", time.Now().UnixNano())
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES($1,'Burn actor boundary') RETURNING id`, code).Scan(&plantID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM plants WHERE id=$1`, plantID)
	})
	return plantID
}

func TestPostgresBurnMoveUsesLockedStateAndDatabaseTime(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Queued)
	service := newBurnService(t, db, time.Minute)

	feeding, err := service.Move(context.Background(), f.actor(), f.batchID, f.version, Feeding)
	if err != nil {
		t.Fatal(err)
	}
	if feeding.Status != Feeding || feeding.Version != f.version+1 {
		t.Fatalf("feeding batch=%#v", feeding)
	}
	burning, err := service.Move(context.Background(), f.actor(), f.batchID, feeding.Version, Burning)
	if err != nil {
		t.Fatal(err)
	}
	if burning.Status != Burning || burning.StartedAt == nil || burning.Version != feeding.Version+1 {
		t.Fatalf("burning batch=%#v", burning)
	}
	var persistedStartedAt, eventAt time.Time
	if err = db.QueryRow(`SELECT started_at FROM incineration_batches WHERE id=$1`, f.batchID).Scan(&persistedStartedAt); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT occurred_at FROM burn_events WHERE batch_id=$1 AND event_type='burning'`, f.batchID).Scan(&eventAt); err != nil {
		t.Fatal(err)
	}
	if !persistedStartedAt.Equal(*burning.StartedAt) || !eventAt.Equal(*burning.StartedAt) {
		t.Fatalf("started=%s event=%s returned=%s", persistedStartedAt, eventAt, *burning.StartedAt)
	}
	events, err := service.Events(context.Background(), f.actor(), f.batchID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Type != string(Feeding) || events[1].Type != string(Burning) || events[1].ActorID != f.userID {
		t.Fatalf("events=%#v", events)
	}
	otherPlantID := newBurnPlant(t, db)
	otherPlantActor := newBurnActor(t, db, otherPlantID, ActorOperator, true)
	if _, err = service.Events(context.Background(), otherPlantActor, f.batchID); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("cross-plant event read error=%v", err)
	}
}

func TestPostgresBurnCompletionRequiresCriticalAlarmClearance(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Cooling)
	service := newBurnService(t, db, time.Minute)

	alarm, err := service.RaiseAlarm(context.Background(), f.actor(), f.batchID, "FURNACE_PRESSURE", Critical, "furnace pressure remains above the shutdown threshold")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.Complete(context.Background(), f.actor(), f.batchID, f.version); !errors.Is(err, ErrCriticalAlarmActive) {
		t.Fatalf("completion error=%v", err)
	}
	var status Status
	var version int64
	var completedAt *time.Time
	if err = db.QueryRow(`SELECT status,version,completed_at FROM incineration_batches WHERE id=$1`, f.batchID).Scan(&status, &version, &completedAt); err != nil {
		t.Fatal(err)
	}
	if status != Cooling || version != f.version || completedAt != nil {
		t.Fatalf("rejected completion changed batch status=%s version=%d completed_at=%v", status, version, completedAt)
	}

	cleared, err := service.ClearAlarm(context.Background(), f.actor(), f.batchID, alarm.ID, alarm.Version)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Active() || cleared.Version != alarm.Version+1 || cleared.ClearedBy == nil || !cleared.ClearedAt.After(alarm.RaisedAt) {
		t.Fatalf("cleared alarm=%#v", cleared)
	}
	completed, err := service.Complete(context.Background(), f.actor(), f.batchID, f.version)
	if err != nil {
		t.Fatal(err)
	}
	if completed.Status != Completed || completed.Version != f.version+1 || completed.CompletedAt == nil {
		t.Fatalf("completed batch=%#v", completed)
	}
	var eventAt time.Time
	if err = db.QueryRow(`SELECT occurred_at FROM burn_events WHERE batch_id=$1 AND event_type='completed'`, f.batchID).Scan(&eventAt); err != nil {
		t.Fatal(err)
	}
	if !eventAt.Equal(*completed.CompletedAt) {
		t.Fatalf("completion event=%s completed_at=%s", eventAt, *completed.CompletedAt)
	}
}

func TestPostgresBurnRecoveryLeaseLifecycleStoresOnlyDigest(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Burning)
	service := newBurnService(t, db, 2*time.Minute)

	aborted, job, err := service.Abort(context.Background(), f.actor(), f.batchID, f.version, "combustion chamber inspection required")
	if err != nil {
		t.Fatal(err)
	}
	if aborted.Status != Aborted || aborted.Version != f.version+1 || job.Status != RecoveryPending || job.Version != 1 {
		t.Fatalf("aborted=%#v recovery=%#v", aborted, job)
	}
	var jobCreatedAt, burnEventAt, recoveryEventAt time.Time
	if err = db.QueryRow(`SELECT created_at FROM burn_recovery_jobs WHERE id=$1`, job.ID).Scan(&jobCreatedAt); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT occurred_at FROM burn_events WHERE batch_id=$1 AND event_type='aborted'`, f.batchID).Scan(&burnEventAt); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT occurred_at FROM burn_recovery_events WHERE recovery_job_id=$1 AND event_type='requested'`, job.ID).Scan(&recoveryEventAt); err != nil {
		t.Fatal(err)
	}
	if !jobCreatedAt.Equal(burnEventAt) || !jobCreatedAt.Equal(recoveryEventAt) {
		t.Fatalf("abort timestamps job=%s burn=%s recovery=%s", jobCreatedAt, burnEventAt, recoveryEventAt)
	}

	lease, err := service.ClaimRecovery(context.Background(), f.actor(), job.ID, job.Version)
	if err != nil {
		t.Fatal(err)
	}
	if lease.Token == "" || lease.Job.Status != RecoveryInProgress || lease.Job.Version != job.Version+1 || lease.Job.LeaseUntil == nil {
		t.Fatalf("claimed lease=%#v", lease)
	}
	var storedDigest []byte
	if err = db.QueryRow(`SELECT lease_token_digest FROM burn_recovery_jobs WHERE id=$1`, job.ID).Scan(&storedDigest); err != nil {
		t.Fatal(err)
	}
	wantDigest, err := recoveryTokenDigest(lease.Token)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(storedDigest, wantDigest) || bytes.Equal(storedDigest, []byte(lease.Token)) {
		t.Fatalf("stored lease value length=%d", len(storedDigest))
	}

	renewed, err := service.RenewRecovery(context.Background(), f.actor(), job.ID, lease.Job.Version, lease.Token)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.Version != lease.Job.Version+1 || renewed.LeaseUntil == nil || !renewed.LeaseUntil.After(*lease.Job.LeaseUntil) {
		t.Fatalf("renewed recovery=%#v", renewed)
	}
	if _, err = service.ReleaseRecovery(context.Background(), f.actor(), job.ID, renewed.Version, "not-the-owner-token"); !errors.Is(err, ErrRecoveryLeaseMismatch) {
		t.Fatalf("wrong-token release error=%v", err)
	}
	released, err := service.ReleaseRecovery(context.Background(), f.actor(), job.ID, renewed.Version, lease.Token)
	if err != nil {
		t.Fatal(err)
	}
	if released.Status != RecoveryPending || released.AssignedTo != nil || released.LeaseUntil != nil || released.Version != renewed.Version+1 {
		t.Fatalf("released recovery=%#v", released)
	}

	reclaimed, err := service.ClaimRecovery(context.Background(), f.actor(), job.ID, released.Version)
	if err != nil {
		t.Fatal(err)
	}
	if reclaimed.Token == lease.Token {
		t.Fatal("released recovery reused its old lease token")
	}
	if _, _, err = service.Resume(context.Background(), f.actor(), f.batchID, aborted.Version-1, job.ID, reclaimed.Job.Version, reclaimed.Token); !errors.Is(err, ErrBatchVersionConflict) {
		t.Fatalf("stale recovery error=%v", err)
	}
	resumed, completedJob, err := service.Resume(context.Background(), f.actor(), f.batchID, aborted.Version, job.ID, reclaimed.Job.Version, reclaimed.Token)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Status != Queued || resumed.Version != aborted.Version+1 || resumed.StartedAt != nil || resumed.CompletedAt != nil {
		t.Fatalf("resumed batch=%#v", resumed)
	}
	if completedJob.Status != RecoveryCompleted || completedJob.Version != reclaimed.Job.Version+1 || completedJob.AssignedTo != nil || completedJob.LeaseUntil != nil || completedJob.CompletedAt == nil {
		t.Fatalf("completed recovery=%#v", completedJob)
	}
	var completedEventAt time.Time
	if err = db.QueryRow(`SELECT occurred_at FROM burn_recovery_events WHERE recovery_job_id=$1 AND event_type='completed'`, job.ID).Scan(&completedEventAt); err != nil {
		t.Fatal(err)
	}
	if !completedEventAt.Equal(*completedJob.CompletedAt) {
		t.Fatalf("completed event=%s completed_at=%s", completedEventAt, *completedJob.CompletedAt)
	}
	var transitions []string
	rows, err := db.Query(`SELECT event_type,from_status,to_status FROM burn_recovery_events WHERE recovery_job_id=$1 ORDER BY occurred_at,id`, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var eventType, from, to string
		if err = rows.Scan(&eventType, &from, &to); err != nil {
			t.Fatal(err)
		}
		transitions = append(transitions, eventType+":"+from+"->"+to)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"requested:none->pending",
		"claimed:pending->in_progress",
		"renewed:in_progress->in_progress",
		"released:in_progress->pending",
		"claimed:pending->in_progress",
		"completed:in_progress->completed",
	}
	if fmt.Sprint(transitions) != fmt.Sprint(want) {
		t.Fatalf("recovery transitions=%v want=%v", transitions, want)
	}
}

func TestPostgresBurnLifecycleRevalidatesActorAfterBatchLock(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Queued)
	service := newBurnService(t, db, time.Minute)
	otherPlantID := newBurnPlant(t, db)
	otherPlantActor := newBurnActor(t, db, otherPlantID, ActorOperator, true)
	inactiveActor := newBurnActor(t, db, f.plantID, ActorOperator, false)
	wrongRoleActor := newBurnActor(t, db, f.plantID, "compliance", true)

	if _, err := service.RaiseAlarm(context.Background(), otherPlantActor, f.batchID, "CROSS_PLANT", Critical, "must not be written"); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("cross-plant alarm error=%v", err)
	}
	if _, err := service.Move(context.Background(), inactiveActor, f.batchID, f.version, Feeding); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("inactive move error=%v", err)
	}
	if _, err := service.Move(context.Background(), wrongRoleActor, f.batchID, f.version, Feeding); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("wrong-role move error=%v", err)
	}
	forgedRole := f.actor()
	forgedRole.Role = ActorAdmin
	if _, err := service.Move(context.Background(), forgedRole, f.batchID, f.version, Feeding); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("forged-role move error=%v", err)
	}
	forgedPlant := f.actor()
	forgedPlant.PlantID = otherPlantID
	if _, err := service.Move(context.Background(), forgedPlant, f.batchID, f.version, Feeding); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("forged-plant move error=%v", err)
	}

	lockTx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lockTx.Rollback()
	if _, err = lockTx.Exec(`SELECT id FROM incineration_batches WHERE id=$1 FOR UPDATE`, f.batchID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		_, moveErr := service.Move(ctx, f.actor(), f.batchID, f.version, Feeding)
		result <- moveErr
	}()
	if _, err = db.Exec(`UPDATE users SET active=false WHERE id=$1`, f.userID); err != nil {
		t.Fatal(err)
	}
	if err = lockTx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = <-result; !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("deactivated actor move error=%v", err)
	}
	if _, err = db.Exec(`UPDATE users SET active=true WHERE id=$1`, f.userID); err != nil {
		t.Fatal(err)
	}
	var status Status
	var events int
	if err = db.QueryRow(`SELECT status FROM incineration_batches WHERE id=$1`, f.batchID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM burn_events WHERE batch_id=$1`, f.batchID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if status != Queued || events != 0 {
		t.Fatalf("unauthorized mutation status=%s events=%d", status, events)
	}
}

func TestPostgresBurnExpiredLeaseCannotBeReleasedAndNextClaimDiscoversWork(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Burning)
	service := newBurnService(t, db, time.Minute)
	_, job, err := service.Abort(context.Background(), f.actor(), f.batchID, f.version, "recover after inspection")
	if err != nil {
		t.Fatal(err)
	}
	lease, err := service.ClaimNextRecovery(context.Background(), f.actor())
	if err != nil || lease.Job.ID != job.ID {
		t.Fatalf("next claim lease=%#v err=%v", lease, err)
	}
	if _, err := db.Exec(`UPDATE burn_recovery_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReleaseRecovery(context.Background(), f.actor(), job.ID, lease.Job.Version, lease.Token); !errors.Is(err, ErrRecoveryLeaseExpired) {
		t.Fatalf("expired release error=%v", err)
	}
	var status string
	var version int64
	if err := db.QueryRow(`SELECT status,version FROM burn_recovery_jobs WHERE id=$1`, job.ID).Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if status != string(RecoveryInProgress) || version != lease.Job.Version {
		t.Fatalf("expired release changed job status=%s version=%d", status, version)
	}
}

func TestPostgresBurnRecoveryConcurrentClaimHasSingleOwner(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Burning)
	service := newBurnService(t, db, time.Minute)
	_, job, err := service.Abort(context.Background(), f.actor(), f.batchID, f.version, "concurrent recovery ownership")
	if err != nil {
		t.Fatal(err)
	}

	type claimResult struct {
		lease RecoveryLease
		err   error
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := make(chan struct{})
	results := make(chan claimResult, 2)
	for range 2 {
		go func() {
			<-start
			lease, claimErr := service.ClaimRecovery(ctx, f.actor(), job.ID, job.Version)
			results <- claimResult{lease: lease, err: claimErr}
		}()
	}
	close(start)
	var winner claimResult
	var succeeded, conflicted int
	for range 2 {
		result := <-results
		switch {
		case result.err == nil:
			succeeded++
			winner = result
		case errors.Is(result.err, ErrRecoveryConflict):
			conflicted++
		default:
			t.Fatalf("unexpected concurrent claim error=%v", result.err)
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("concurrent claims succeeded=%d conflicted=%d", succeeded, conflicted)
	}
	var assignedTo, version int64
	var digest []byte
	if err = db.QueryRow(`SELECT assigned_to,lease_token_digest,version FROM burn_recovery_jobs WHERE id=$1`, job.ID).Scan(&assignedTo, &digest, &version); err != nil {
		t.Fatal(err)
	}
	winnerDigest, err := recoveryTokenDigest(winner.lease.Token)
	if err != nil {
		t.Fatal(err)
	}
	if assignedTo != f.userID || !bytes.Equal(digest, winnerDigest) || version != winner.lease.Job.Version {
		t.Fatalf("persisted owner actor=%d version=%d winner=%#v", assignedTo, version, winner)
	}
	var claimedEvents int
	if err = db.QueryRow(`SELECT count(*) FROM burn_recovery_events WHERE recovery_job_id=$1 AND event_type='claimed'`, job.ID).Scan(&claimedEvents); err != nil {
		t.Fatal(err)
	}
	if claimedEvents != 1 {
		t.Fatalf("concurrent claims wrote %d claim events", claimedEvents)
	}
}

func TestPostgresBurnRecoveryWorkerResumesSafeAbortedBatch(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Burning)
	service := newBurnService(t, db, time.Minute)
	_, job, err := service.Abort(context.Background(), f.actor(), f.batchID, f.version, "worker recovery")
	if err != nil {
		t.Fatal(err)
	}
	worker, err := NewRecoveryWorker(service, f.actor(), 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := worker.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("worker result=%v", err)
	}
	var status string
	if err := db.QueryRowContext(context.Background(), `SELECT status FROM incineration_batches WHERE id=$1`, f.batchID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != string(Queued) {
		t.Fatalf("batch status=%s", status)
	}
	var jobStatus string
	if err := db.QueryRowContext(context.Background(), `SELECT status FROM burn_recovery_jobs WHERE id=$1`, job.ID).Scan(&jobStatus); err != nil {
		t.Fatal(err)
	}
	if jobStatus != string(RecoveryCompleted) {
		t.Fatalf("recovery status=%s", jobStatus)
	}
}

func TestPostgresBurnCompletionAndCriticalAlarmSerialize(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Cooling)
	service := newBurnService(t, db, time.Minute)
	type operationResult struct {
		operation string
		err       error
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := make(chan struct{})
	results := make(chan operationResult, 2)
	go func() {
		<-start
		_, err := service.Complete(ctx, f.actor(), f.batchID, f.version)
		results <- operationResult{operation: "complete", err: err}
	}()
	go func() {
		<-start
		_, err := service.RaiseAlarm(ctx, f.actor(), f.batchID, "CONCURRENT_CRITICAL", Critical, "completion must serialize with this alarm")
		results <- operationResult{operation: "raise", err: err}
	}()
	close(start)
	var succeeded int
	for range 2 {
		result := <-results
		if result.err == nil {
			succeeded++
			continue
		}
		if result.operation == "complete" && !errors.Is(result.err, ErrCriticalAlarmActive) {
			t.Fatalf("completion race error=%v", result.err)
		}
		if result.operation == "raise" && !errors.Is(result.err, ErrBatchStateConflict) {
			t.Fatalf("alarm race error=%v", result.err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("serialized operations succeeded=%d", succeeded)
	}
	var status Status
	var activeCritical int
	if err := db.QueryRow(`SELECT status FROM incineration_batches WHERE id=$1`, f.batchID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM burn_alarms WHERE batch_id=$1 AND level='critical' AND cleared_at IS NULL`, f.batchID).Scan(&activeCritical); err != nil {
		t.Fatal(err)
	}
	if status == Completed && activeCritical != 0 {
		t.Fatalf("completed batch retained %d active critical alarms", activeCritical)
	}
	if status == Cooling && activeCritical != 1 {
		t.Fatalf("cooling race result has active critical alarms=%d", activeCritical)
	}
}

func TestPostgresBurnClockIsReadAfterLockAndContextCancelsWait(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Queued)
	service := newBurnService(t, db, time.Minute)

	lockTx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lockTx.Exec(`SELECT id FROM incineration_batches WHERE id=$1 FOR UPDATE`, f.batchID); err != nil {
		t.Fatal(err)
	}
	cancelCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	canceled := make(chan error, 1)
	go func() {
		_, moveErr := service.Move(cancelCtx, f.actor(), f.batchID, f.version, Feeding)
		canceled <- moveErr
	}()
	if err = <-canceled; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lock-wait cancellation error=%v", err)
	}
	if err = lockTx.Rollback(); err != nil {
		t.Fatal(err)
	}

	lockTx, err = db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lockTx.Rollback()
	if _, err = lockTx.Exec(`SELECT id FROM incineration_batches WHERE id=$1 FOR UPDATE`, f.batchID); err != nil {
		t.Fatal(err)
	}
	result := make(chan struct {
		batch Batch
		err   error
	}, 1)
	go func() {
		batch, moveErr := service.Move(context.Background(), f.actor(), f.batchID, f.version, Feeding)
		result <- struct {
			batch Batch
			err   error
		}{batch: batch, err: moveErr}
	}()
	var beforeUnlock time.Time
	if err = db.QueryRow(`SELECT clock_timestamp()`).Scan(&beforeUnlock); err != nil {
		t.Fatal(err)
	}
	if err = lockTx.Commit(); err != nil {
		t.Fatal(err)
	}
	moved := <-result
	if moved.err != nil {
		t.Fatal(moved.err)
	}
	var eventAt time.Time
	if err = db.QueryRow(`SELECT occurred_at FROM burn_events WHERE batch_id=$1 AND event_type='feeding'`, f.batchID).Scan(&eventAt); err != nil {
		t.Fatal(err)
	}
	if eventAt.Before(beforeUnlock) {
		t.Fatalf("event time %s precedes lock release observation %s", eventAt, beforeUnlock)
	}
}

func TestPostgresBurnSchemaRejectsCrossPlantLifecycleRows(t *testing.T) {
	db := burnIntegrationDB(t)
	first := newBurnFixture(t, db, Burning)
	second := newBurnFixture(t, db, Burning)
	service := newBurnService(t, db, time.Minute)
	_, firstJob, err := service.Abort(context.Background(), first.actor(), first.batchID, first.version, "first recovery job")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = db.Exec(`
		INSERT INTO burn_events(plant_id,batch_id,event_type,payload,occurred_at,actor_id)
		VALUES($1,$2,'forged','{}',clock_timestamp(),$3)`, first.plantID, first.batchID, second.userID); err == nil {
		t.Fatal("burn event accepted an actor from another plant")
	}
	if _, err = db.Exec(`
		INSERT INTO burn_alarms(plant_id,batch_id,code,level,message,raised_at,raised_by)
		VALUES($1,$2,'FORGED','critical','cross plant',clock_timestamp(),$3)`, first.plantID, first.batchID, second.userID); err == nil {
		t.Fatal("burn alarm accepted an actor from another plant")
	}
	if _, err = db.Exec(`
		UPDATE burn_recovery_jobs
		SET status='in_progress',assigned_to=$1,lease_token_digest=decode(repeat('00',32),'hex'),lease_until=clock_timestamp()+interval '1 minute'
		WHERE id=$2`, second.userID, firstJob.ID); err == nil {
		t.Fatal("recovery job accepted an owner from another plant")
	}
	if _, err = db.Exec(`
		INSERT INTO burn_recovery_events(
			plant_id,recovery_job_id,batch_id,event_type,from_status,to_status,actor_id,details,occurred_at
		) VALUES($1,$2,$3,'claimed','pending','in_progress',$4,'{}',clock_timestamp())`, second.plantID, firstJob.ID, second.batchID, second.userID); err == nil {
		t.Fatal("recovery event accepted a job, batch, and plant from different aggregates")
	}
	var plaintextColumns, digestColumns int
	if err = db.QueryRow(`SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='burn_recovery_jobs' AND column_name='lease_token'`).Scan(&plaintextColumns); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='burn_recovery_jobs' AND column_name='lease_token_digest'`).Scan(&digestColumns); err != nil {
		t.Fatal(err)
	}
	if plaintextColumns != 0 || digestColumns != 1 {
		t.Fatalf("lease columns plaintext=%d digest=%d", plaintextColumns, digestColumns)
	}
}

func TestPostgresBurnMigrationLedgerAndDigestPrimitive(t *testing.T) {
	db := burnIntegrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := platform.ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("repeat migration application: %v", err)
	}
	var applied int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE version='008_burn_lifecycle_hardening.sql'`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 1 {
		t.Fatalf("008 migration ledger entries=%d", applied)
	}
	var postgresDigest []byte
	if err := db.QueryRowContext(ctx, `SELECT sha256(convert_to($1,'UTF8'))`, "migration-lease-token").Scan(&postgresDigest); err != nil {
		t.Fatal(err)
	}
	goDigest, err := recoveryTokenDigest("migration-lease-token")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(postgresDigest, goDigest) {
		t.Fatalf("PostgreSQL digest=%x Go digest=%x", postgresDigest, goDigest)
	}
	var requiredConstraints int
	if err = db.QueryRowContext(ctx, `
		SELECT count(*) FROM pg_constraint
		WHERE conname IN (
			'burn_events_actor_plant_fkey',
			'burn_alarms_batch_plant_fkey',
			'burn_recovery_jobs_lifecycle_check',
			'burn_recovery_events_job_batch_plant_fkey'
		)`).Scan(&requiredConstraints); err != nil {
		t.Fatal(err)
	}
	if requiredConstraints != 4 {
		t.Fatalf("burn hardening constraints=%d", requiredConstraints)
	}
}

func TestPostgresBurnHardeningMigratesLegacyLeaseAndPlantOwnership(t *testing.T) {
	db := burnIntegrationDB(t)
	migration, err := os.ReadFile("../../migrations/008_burn_lifecycle_hardening.sql")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	schema := fmt.Sprintf("burn_legacy_%d", time.Now().UnixNano())
	if _, err = tx.Exec(`CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`SET LOCAL search_path TO ` + schema); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(legacyBurnSchema); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`
		INSERT INTO plants(id) VALUES(1),(2);
		INSERT INTO users(id,plant_id) VALUES(11,1),(22,2);
		INSERT INTO incineration_batches(id,plant_id) VALUES(101,1);
		INSERT INTO burn_events(batch_id,event_type,payload,occurred_at,actor_id)
		VALUES(101,'burning','{}',clock_timestamp(),11);
		INSERT INTO burn_alarms(batch_id,code,level,message,raised_at,raised_by)
		VALUES(101,'LEGACY','warning','legacy warning',clock_timestamp(),11);
		INSERT INTO burn_recovery_jobs(
			id,batch_id,status,reason,requested_by,assigned_to,lease_token,lease_until,created_at
		) VALUES(1001,101,'in_progress','legacy recovery',11,11,'legacy-lease-token',clock_timestamp()+interval '5 minutes',clock_timestamp());
		INSERT INTO burn_recovery_events(
			recovery_job_id,batch_id,event_type,from_status,to_status,actor_id,details,occurred_at
		) VALUES(1001,101,'claimed','pending','in_progress',11,'{}',clock_timestamp());`); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`
		INSERT INTO burn_events(batch_id,event_type,payload,occurred_at,actor_id)
		VALUES(101,'system','{}',clock_timestamp(),NULL);
		INSERT INTO burn_recovery_jobs(
			id,batch_id,status,reason,requested_by,created_at
		) VALUES(1002,101,'pending','legacy system recovery',NULL,clock_timestamp());
		INSERT INTO burn_recovery_events(
			recovery_job_id,batch_id,event_type,from_status,to_status,actor_id,details,occurred_at
		) VALUES(1002,101,'requested','none','pending',NULL,'{}',clock_timestamp());`); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(string(migration)); err != nil {
		t.Fatalf("migrate legacy burn schema: %v", err)
	}
	var digest []byte
	var plantID int64
	if err = tx.QueryRow(`SELECT plant_id,lease_token_digest FROM burn_recovery_jobs WHERE id=1001`).Scan(&plantID, &digest); err != nil {
		t.Fatal(err)
	}
	wantDigest, err := recoveryTokenDigest("legacy-lease-token")
	if err != nil {
		t.Fatal(err)
	}
	if plantID != 1 || !bytes.Equal(digest, wantDigest) {
		t.Fatalf("migrated plant=%d digest=%x want=%x", plantID, digest, wantDigest)
	}
	var plaintextColumns, ownedRows int
	if err = tx.QueryRow(`
		SELECT count(*) FROM information_schema.columns
		WHERE table_schema=$1 AND table_name='burn_recovery_jobs' AND column_name='lease_token'`, schema).Scan(&plaintextColumns); err != nil {
		t.Fatal(err)
	}
	if err = tx.QueryRow(`
		SELECT
			(SELECT count(*) FROM burn_events WHERE plant_id=1) +
			(SELECT count(*) FROM burn_alarms WHERE plant_id=1) +
			(SELECT count(*) FROM burn_recovery_events WHERE plant_id=1)`).Scan(&ownedRows); err != nil {
		t.Fatal(err)
	}
	if plaintextColumns != 0 || ownedRows != 5 {
		t.Fatalf("legacy plaintext columns=%d owned rows=%d", plaintextColumns, ownedRows)
	}
	var nullActors, nullRequesters int
	if err = tx.QueryRow(`SELECT count(*) FROM burn_events WHERE plant_id=1 AND actor_id IS NULL`).Scan(&nullActors); err != nil {
		t.Fatal(err)
	}
	if err = tx.QueryRow(`SELECT count(*) FROM burn_recovery_jobs WHERE plant_id=1 AND requested_by IS NULL`).Scan(&nullRequesters); err != nil {
		t.Fatal(err)
	}
	if nullActors != 1 || nullRequesters != 1 {
		t.Fatalf("legacy nullable ownership lost actors=%d requesters=%d", nullActors, nullRequesters)
	}
}

func TestPostgresBurnHardeningRejectsLegacyCrossPlantRows(t *testing.T) {
	db := burnIntegrationDB(t)
	migration, err := os.ReadFile("../../migrations/008_burn_lifecycle_hardening.sql")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	schema := fmt.Sprintf("burn_invalid_%d", time.Now().UnixNano())
	if _, err = tx.Exec(`CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`SET LOCAL search_path TO ` + schema); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(legacyBurnSchema); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`
		INSERT INTO plants(id) VALUES(1),(2);
		INSERT INTO users(id,plant_id) VALUES(11,1),(22,2);
		INSERT INTO incineration_batches(id,plant_id) VALUES(101,1);
		INSERT INTO burn_events(batch_id,event_type,payload,occurred_at,actor_id)
		VALUES(101,'burning','{}',clock_timestamp(),22);`); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(string(migration)); err == nil {
		t.Fatal("burn hardening accepted a legacy cross-plant event")
	}
}

const legacyBurnSchema = `
CREATE TABLE plants (id BIGINT PRIMARY KEY);
CREATE TABLE users (
  id BIGINT PRIMARY KEY,
  plant_id BIGINT NOT NULL REFERENCES plants(id)
);
CREATE TABLE incineration_batches (
  id BIGINT PRIMARY KEY,
  plant_id BIGINT NOT NULL REFERENCES plants(id)
);
CREATE TABLE burn_events (
  id BIGSERIAL PRIMARY KEY,
  batch_id BIGINT NOT NULL REFERENCES incineration_batches(id),
  event_type TEXT NOT NULL,
  payload JSONB NOT NULL,
  occurred_at TIMESTAMPTZ NOT NULL,
  actor_id BIGINT REFERENCES users(id)
);
CREATE TABLE burn_alarms (
  id BIGSERIAL PRIMARY KEY,
  batch_id BIGINT NOT NULL REFERENCES incineration_batches(id) ON DELETE CASCADE,
  code TEXT NOT NULL,
  level TEXT NOT NULL CHECK (level IN ('info','warning','critical')),
  message TEXT NOT NULL,
  raised_at TIMESTAMPTZ NOT NULL,
  raised_by BIGINT NOT NULL REFERENCES users(id),
  cleared_at TIMESTAMPTZ,
  cleared_by BIGINT REFERENCES users(id),
  version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
  CHECK (cleared_at IS NULL OR cleared_at >= raised_at),
  CHECK ((cleared_at IS NULL AND cleared_by IS NULL) OR (cleared_at IS NOT NULL AND cleared_by IS NOT NULL))
);
CREATE TABLE burn_recovery_jobs (
  id BIGINT PRIMARY KEY,
  batch_id BIGINT NOT NULL REFERENCES incineration_batches(id) ON DELETE CASCADE,
  status TEXT NOT NULL CHECK (status IN ('pending','in_progress','completed','cancelled')),
  reason TEXT NOT NULL,
  requested_by BIGINT REFERENCES users(id),
  assigned_to BIGINT REFERENCES users(id),
  lease_token TEXT,
  lease_until TIMESTAMPTZ,
  version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
  created_at TIMESTAMPTZ NOT NULL,
  completed_at TIMESTAMPTZ,
  CHECK (
    (status = 'pending' AND assigned_to IS NULL AND lease_token IS NULL AND lease_until IS NULL AND completed_at IS NULL)
    OR (status = 'in_progress' AND assigned_to IS NOT NULL AND lease_token IS NOT NULL AND lease_until IS NOT NULL AND completed_at IS NULL)
    OR (status = 'completed' AND lease_token IS NULL AND lease_until IS NULL AND completed_at IS NOT NULL)
    OR (status = 'cancelled' AND lease_token IS NULL AND lease_until IS NULL AND completed_at IS NOT NULL)
  )
);
CREATE TABLE burn_recovery_events (
  id BIGSERIAL PRIMARY KEY,
  recovery_job_id BIGINT NOT NULL REFERENCES burn_recovery_jobs(id) ON DELETE CASCADE,
  batch_id BIGINT NOT NULL REFERENCES incineration_batches(id) ON DELETE CASCADE,
  event_type TEXT NOT NULL CHECK (event_type IN ('requested','claimed','completed','cancelled')),
  from_status TEXT NOT NULL,
  to_status TEXT NOT NULL,
  actor_id BIGINT REFERENCES users(id),
  details JSONB NOT NULL,
  occurred_at TIMESTAMPTZ NOT NULL
);`

func TestPostgresBurnAlarmMutationRollsBackWhenAuditEventFails(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Burning)
	service := newBurnService(t, db, time.Minute)
	alarm, err := service.RaiseAlarm(context.Background(), f.actor(), f.batchID, "ROLLBACK", Warning, "alarm clear must remain atomic with its audit event")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err = db.ExecContext(ctx, `DROP TRIGGER IF EXISTS gofire_fail_burn_event_trigger ON burn_events`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `DROP FUNCTION IF EXISTS gofire_fail_burn_event()`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `CREATE OR REPLACE FUNCTION gofire_fail_burn_event() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced burn event outage'; END; $$`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DROP TRIGGER IF EXISTS gofire_fail_burn_event_trigger ON burn_events`)
		_, _ = db.ExecContext(cleanupCtx, `DROP FUNCTION IF EXISTS gofire_fail_burn_event()`)
	})
	if _, err = db.ExecContext(ctx, `CREATE TRIGGER gofire_fail_burn_event_trigger BEFORE INSERT ON burn_events FOR EACH ROW EXECUTE FUNCTION gofire_fail_burn_event()`); err != nil {
		t.Fatal(err)
	}
	if _, err = service.ClearAlarm(ctx, f.actor(), f.batchID, alarm.ID, alarm.Version); err == nil || !strings.Contains(err.Error(), "forced burn event outage") {
		t.Fatalf("clear alarm error=%v", err)
	}
	var clearedAt *time.Time
	var version int64
	if err = db.QueryRowContext(ctx, `SELECT cleared_at,version FROM burn_alarms WHERE id=$1`, alarm.ID).Scan(&clearedAt, &version); err != nil {
		t.Fatal(err)
	}
	if clearedAt != nil || version != alarm.Version {
		t.Fatalf("partial alarm clear cleared_at=%v version=%d", clearedAt, version)
	}
}

func TestPostgresBurnAbortRollsBackWhenRecoveryEventFails(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Burning)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, `DROP TRIGGER IF EXISTS gofire_fail_burn_recovery_event_trigger ON burn_recovery_events`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DROP FUNCTION IF EXISTS gofire_fail_burn_recovery_event()`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE OR REPLACE FUNCTION gofire_fail_burn_recovery_event() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced recovery event outage'; END; $$`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DROP TRIGGER IF EXISTS gofire_fail_burn_recovery_event_trigger ON burn_recovery_events`)
		_, _ = db.ExecContext(cleanupCtx, `DROP FUNCTION IF EXISTS gofire_fail_burn_recovery_event()`)
	})
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER gofire_fail_burn_recovery_event_trigger BEFORE INSERT ON burn_recovery_events FOR EACH ROW EXECUTE FUNCTION gofire_fail_burn_recovery_event()`); err != nil {
		t.Fatal(err)
	}
	service := newBurnService(t, db, time.Minute)
	_, _, err := service.Abort(ctx, f.actor(), f.batchID, f.version, "forced rollback inspection")
	if err == nil || !strings.Contains(err.Error(), "forced recovery event outage") {
		t.Fatalf("abort error=%v", err)
	}
	var status Status
	var version, jobs, events int64
	if err = db.QueryRowContext(ctx, `SELECT status,version FROM incineration_batches WHERE id=$1`, f.batchID).Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM burn_recovery_jobs WHERE batch_id=$1`, f.batchID).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM burn_events WHERE batch_id=$1`, f.batchID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if status != Burning || version != f.version || jobs != 0 || events != 0 {
		t.Fatalf("partial abort status=%s version=%d jobs=%d events=%d", status, version, jobs, events)
	}
}
