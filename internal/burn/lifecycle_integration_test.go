package burn

import (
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
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := platform.ApplyMigrations(ctx, db); err != nil {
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
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_kg) VALUES($1,'Burn supplier',$2,1000) RETURNING id`, f.plantID, "BURN-PERMIT-"+suffix).Scan(&f.contractID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_deliveries(contract_id,external_ref,status,declared_kg) VALUES($1,$2,'accepted',100) RETURNING id`, f.contractID, "BURN-DELIVERY-"+suffix).Scan(&f.deliveryID); err != nil {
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
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM burn_events WHERE batch_id=$1`, f.batchID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM incineration_batches WHERE id=$1`, f.batchID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_deliveries WHERE id=$1`, f.deliveryID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_contracts WHERE id=$1`, f.contractID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM users WHERE id=$1`, f.userID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM plants WHERE id=$1`, f.plantID)
	})
	return f
}

func newBurnActor(t *testing.T, db *sql.DB, plantID int64, role string, active bool) int64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var actorID int64
	username := fmt.Sprintf("burn-%s-%d", role, time.Now().UnixNano())
	if err := db.QueryRowContext(ctx, `
		INSERT INTO users(plant_id,username,role,password_hash,active)
		VALUES($1,$2,$3,'test',$4) RETURNING id`, plantID, username, role, active).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM users WHERE id=$1`, actorID)
	})
	return actorID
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

func TestPostgresBurnCompletionRequiresCriticalAlarmClearance(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Cooling)
	now := time.Date(2026, 8, 23, 3, 0, 0, 0, time.UTC)
	service := LifecycleService{Repository: Repository{DB: db}, Clock: func() time.Time { return now }}

	alarm, err := service.RaiseAlarm(context.Background(), f.batchID, f.userID, "FURNACE_PRESSURE", Critical, "furnace pressure remains above the shutdown threshold")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.Complete(context.Background(), f.batchID, f.version, f.userID); !errors.Is(err, ErrCriticalAlarmActive) {
		t.Fatalf("completion error=%v", err)
	}
	var status Status
	var version int64
	var completedAt *time.Time
	if err := db.QueryRow(`SELECT status,version,completed_at FROM incineration_batches WHERE id=$1`, f.batchID).Scan(&status, &version, &completedAt); err != nil {
		t.Fatal(err)
	}
	if status != Cooling || version != f.version || completedAt != nil {
		t.Fatalf("rejected completion changed batch status=%s version=%d completed_at=%v", status, version, completedAt)
	}

	now = now.Add(time.Minute)
	cleared, err := service.ClearAlarm(context.Background(), f.batchID, alarm.ID, alarm.Version, f.userID)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Active() || cleared.Version != alarm.Version+1 || cleared.ClearedBy == nil {
		t.Fatalf("cleared alarm=%#v", cleared)
	}
	now = now.Add(time.Minute)
	completed, err := service.Complete(context.Background(), f.batchID, f.version, f.userID)
	if err != nil {
		t.Fatal(err)
	}
	if completed.Status != Completed || completed.Version != f.version+1 || completed.CompletedAt == nil || !completed.CompletedAt.Equal(now) {
		t.Fatalf("completed batch=%#v", completed)
	}
	var completionEvents int
	if err := db.QueryRow(`SELECT count(*) FROM burn_events WHERE batch_id=$1 AND event_type='completed'`, f.batchID).Scan(&completionEvents); err != nil {
		t.Fatal(err)
	}
	if completionEvents != 1 {
		t.Fatalf("completion events=%d", completionEvents)
	}
}

func TestPostgresBurnAbortAndRecoveryAreVersionedAndReleaseLease(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Burning)
	now := time.Date(2026, 8, 23, 4, 0, 0, 0, time.UTC)
	service := LifecycleService{Repository: Repository{DB: db}, Clock: func() time.Time { return now }}

	aborted, job, err := service.Abort(context.Background(), f.batchID, f.version, f.userID, "combustion chamber inspection required")
	if err != nil {
		t.Fatal(err)
	}
	if aborted.Status != Aborted || aborted.Version != f.version+1 || job.Status != RecoveryPending || job.Version != 1 {
		t.Fatalf("aborted=%#v recovery=%#v", aborted, job)
	}
	now = now.Add(time.Minute)
	claimed, err := service.ClaimRecovery(context.Background(), job.ID, job.Version, f.userID, "recovery-lease-token", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.Status != RecoveryInProgress || claimed.Version != job.Version+1 || claimed.LeaseToken == nil || claimed.LeaseUntil == nil {
		t.Fatalf("claimed recovery=%#v", claimed)
	}
	if _, err = service.ClaimRecovery(context.Background(), job.ID, claimed.Version, f.userID, "premature-replacement", 15*time.Minute); !errors.Is(err, ErrRecoveryConflict) {
		t.Fatalf("active lease replacement error=%v", err)
	}
	if _, err = db.Exec(`UPDATE burn_recovery_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, job.ID); err != nil {
		t.Fatal(err)
	}
	claimed, err = service.ClaimRecovery(context.Background(), job.ID, claimed.Version, f.userID, "replacement-lease-token", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.Version != job.Version+2 || claimed.LeaseToken == nil || *claimed.LeaseToken != "replacement-lease-token" {
		t.Fatalf("reclaimed recovery=%#v", claimed)
	}

	now = now.Add(time.Minute)
	_, _, err = service.Resume(context.Background(), f.batchID, aborted.Version-1, claimed.ID, claimed.Version, f.userID, "replacement-lease-token")
	if !errors.Is(err, ErrBatchVersionConflict) {
		t.Fatalf("stale recovery error=%v", err)
	}
	var persistedStatus RecoveryJobStatus
	var persistedToken *string
	var persistedJobVersion int64
	if err := db.QueryRow(`SELECT status,lease_token,version FROM burn_recovery_jobs WHERE id=$1`, claimed.ID).Scan(&persistedStatus, &persistedToken, &persistedJobVersion); err != nil {
		t.Fatal(err)
	}
	if persistedStatus != RecoveryInProgress || persistedToken == nil || *persistedToken != "replacement-lease-token" || persistedJobVersion != claimed.Version {
		t.Fatalf("conflict released recovery resources status=%s token=%v version=%d", persistedStatus, persistedToken, persistedJobVersion)
	}

	resumed, completedJob, err := service.Resume(context.Background(), f.batchID, aborted.Version, claimed.ID, claimed.Version, f.userID, "replacement-lease-token")
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Status != Queued || resumed.Version != aborted.Version+1 || resumed.StartedAt != nil || resumed.CompletedAt != nil {
		t.Fatalf("resumed batch=%#v", resumed)
	}
	if completedJob.Status != RecoveryCompleted || completedJob.Version != claimed.Version+1 || completedJob.AssignedTo != nil || completedJob.LeaseToken != nil || completedJob.LeaseUntil != nil || completedJob.CompletedAt == nil {
		t.Fatalf("completed recovery=%#v", completedJob)
	}
	var recoveryEvents, burnEvents int
	if err := db.QueryRow(`SELECT count(*) FROM burn_recovery_events WHERE recovery_job_id=$1`, job.ID).Scan(&recoveryEvents); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM burn_events WHERE batch_id=$1 AND event_type IN ('aborted','recovered')`, f.batchID).Scan(&burnEvents); err != nil {
		t.Fatal(err)
	}
	if recoveryEvents != 4 || burnEvents != 2 {
		t.Fatalf("recovery events=%d burn events=%d", recoveryEvents, burnEvents)
	}
	rows, err := db.Query(`SELECT from_status,to_status FROM burn_recovery_events WHERE recovery_job_id=$1 ORDER BY occurred_at,id`, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var transitions []string
	for rows.Next() {
		var from, to string
		if err = rows.Scan(&from, &to); err != nil {
			t.Fatal(err)
		}
		transitions = append(transitions, from+"->"+to)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	wantTransitions := []string{"none->pending", "pending->in_progress", "in_progress->in_progress", "in_progress->completed"}
	if fmt.Sprint(transitions) != fmt.Sprint(wantTransitions) {
		t.Fatalf("recovery audit transitions=%v want=%v", transitions, wantTransitions)
	}
}

func TestPostgresBurnLifecycleRejectsUnauthorizedActors(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Cooling)
	otherPlantID := newBurnPlant(t, db)
	otherPlantActor := newBurnActor(t, db, otherPlantID, "operator", true)
	inactiveActor := newBurnActor(t, db, f.plantID, "operator", false)
	wrongRoleActor := newBurnActor(t, db, f.plantID, "compliance", true)
	now := time.Date(2026, 8, 23, 6, 0, 0, 0, time.UTC)
	service := LifecycleService{Repository: Repository{DB: db}, Clock: func() time.Time { return now }}

	if _, err := service.RaiseAlarm(context.Background(), f.batchID, otherPlantActor, "CROSS_PLANT", Critical, "must not be written"); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("cross-plant alarm error=%v", err)
	}
	if _, err := service.Complete(context.Background(), f.batchID, f.version, inactiveActor); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("inactive completion error=%v", err)
	}
	if _, _, err := service.Abort(context.Background(), f.batchID, f.version, wrongRoleActor, "must not create recovery work"); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("wrong-role abort error=%v", err)
	}

	var status Status
	var version, alarms, jobs, events int64
	if err := db.QueryRow(`SELECT status,version FROM incineration_batches WHERE id=$1`, f.batchID).Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM burn_alarms WHERE batch_id=$1`, f.batchID).Scan(&alarms); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM burn_recovery_jobs WHERE batch_id=$1`, f.batchID).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM burn_events WHERE batch_id=$1`, f.batchID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if status != Cooling || version != f.version || alarms != 0 || jobs != 0 || events != 0 {
		t.Fatalf("unauthorized mutation status=%s version=%d alarms=%d jobs=%d events=%d", status, version, alarms, jobs, events)
	}
}

func TestPostgresBurnRecoveryRejectsCrossPlantClaimAndResume(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Burning)
	otherPlantID := newBurnPlant(t, db)
	otherPlantActor := newBurnActor(t, db, otherPlantID, "operator", true)
	wrongRoleActor := newBurnActor(t, db, f.plantID, "maintenance", true)
	now := time.Date(2026, 8, 23, 6, 30, 0, 0, time.UTC)
	service := LifecycleService{Repository: Repository{DB: db}, Clock: func() time.Time { return now }}

	aborted, job, err := service.Abort(context.Background(), f.batchID, f.version, f.userID, "inspect refractory lining")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ClaimRecovery(context.Background(), job.ID, job.Version, otherPlantActor, "cross-plant-token", time.Minute); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("cross-plant claim error=%v", err)
	}
	claimed, err := service.ClaimRecovery(context.Background(), job.ID, job.Version, f.userID, "owner-token", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = service.Resume(context.Background(), f.batchID, aborted.Version, job.ID, claimed.Version, wrongRoleActor, "owner-token"); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("wrong-role resume error=%v", err)
	}
	if _, _, err = service.Resume(context.Background(), f.batchID, aborted.Version, job.ID, claimed.Version, otherPlantActor, "owner-token"); !errors.Is(err, ErrActorForbidden) {
		t.Fatalf("cross-plant resume error=%v", err)
	}
	var status RecoveryJobStatus
	var assignedTo int64
	var token string
	if err := db.QueryRow(`SELECT status,assigned_to,lease_token FROM burn_recovery_jobs WHERE id=$1`, job.ID).Scan(&status, &assignedTo, &token); err != nil {
		t.Fatal(err)
	}
	if status != RecoveryInProgress || assignedTo != f.userID || token != "owner-token" {
		t.Fatalf("unauthorized recovery changed job status=%s actor=%d token=%s", status, assignedTo, token)
	}
}

func TestPostgresBurnRecoveryConcurrentClaimHasSingleOwner(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Burning)
	now := time.Date(2026, 8, 23, 7, 0, 0, 0, time.UTC)
	service := LifecycleService{Repository: Repository{DB: db}, Clock: func() time.Time { return now }}
	_, job, err := service.Abort(context.Background(), f.batchID, f.version, f.userID, "concurrent recovery ownership")
	if err != nil {
		t.Fatal(err)
	}

	type claimResult struct {
		token string
		job   RecoveryJob
		err   error
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := make(chan struct{})
	results := make(chan claimResult, 2)
	for _, token := range []string{"concurrent-owner-a", "concurrent-owner-b"} {
		token := token
		go func() {
			<-start
			claimed, claimErr := service.ClaimRecovery(ctx, job.ID, job.Version, f.userID, token, time.Minute)
			results <- claimResult{token: token, job: claimed, err: claimErr}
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
	var status RecoveryJobStatus
	var assignedTo, version int64
	var token string
	if err := db.QueryRow(`SELECT status,assigned_to,lease_token,version FROM burn_recovery_jobs WHERE id=$1`, job.ID).Scan(&status, &assignedTo, &token, &version); err != nil {
		t.Fatal(err)
	}
	if status != RecoveryInProgress || assignedTo != f.userID || token != winner.token || version != winner.job.Version {
		t.Fatalf("persisted concurrent owner status=%s actor=%d token=%s version=%d winner=%#v", status, assignedTo, token, version, winner)
	}
	var claimedEvents int
	if err := db.QueryRow(`SELECT count(*) FROM burn_recovery_events WHERE recovery_job_id=$1 AND event_type='claimed'`, job.ID).Scan(&claimedEvents); err != nil {
		t.Fatal(err)
	}
	if claimedEvents != 1 {
		t.Fatalf("concurrent claims wrote %d claim events", claimedEvents)
	}
}

func TestPostgresBurnCompletionAndCriticalAlarmSerialize(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Cooling)
	now := time.Date(2026, 8, 23, 7, 30, 0, 0, time.UTC)
	service := LifecycleService{Repository: Repository{DB: db}, Clock: func() time.Time { return now }}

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
		_, err := service.Complete(ctx, f.batchID, f.version, f.userID)
		results <- operationResult{operation: "complete", err: err}
	}()
	go func() {
		<-start
		_, err := service.RaiseAlarm(ctx, f.batchID, f.userID, "CONCURRENT_CRITICAL", Critical, "completion must serialize with this alarm")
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

func TestPostgresBurnRecoveryUsesDatabaseClockAfterLockWait(t *testing.T) {
	db := burnIntegrationDB(t)
	f := newBurnFixture(t, db, Burning)
	now := time.Date(2026, 8, 23, 8, 0, 0, 0, time.UTC)
	service := LifecycleService{Repository: Repository{DB: db}, Clock: func() time.Time { return now }}
	_, job, err := service.Abort(context.Background(), f.batchID, f.version, f.userID, "lease clock arbitration")
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := service.ClaimRecovery(context.Background(), job.ID, job.Version, f.userID, "expiring-owner", 400*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.LeaseUntil == nil {
		t.Fatal("claimed lease has no deadline")
	}

	lockTx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lockTx.Rollback()
	if _, err = lockTx.Exec(`SELECT id FROM incineration_batches WHERE id=$1 FOR UPDATE`, f.batchID); err != nil {
		t.Fatal(err)
	}
	type reclaimResult struct {
		job RecoveryJob
		err error
	}
	started := make(chan struct{})
	result := make(chan reclaimResult, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		close(started)
		reclaimed, reclaimErr := service.ClaimRecovery(ctx, job.ID, claimed.Version, f.userID, "post-wait-owner", time.Minute)
		result <- reclaimResult{job: reclaimed, err: reclaimErr}
	}()
	<-started
	if wait := time.Until(*claimed.LeaseUntil) + 100*time.Millisecond; wait > 0 {
		time.Sleep(wait)
	}
	if err = lockTx.Commit(); err != nil {
		t.Fatal(err)
	}
	reclaimed := <-result
	if reclaimed.err != nil {
		t.Fatalf("reclaim after lock wait error=%v", reclaimed.err)
	}
	if reclaimed.job.LeaseToken == nil || *reclaimed.job.LeaseToken != "post-wait-owner" || reclaimed.job.Version != claimed.Version+1 {
		t.Fatalf("reclaimed job=%#v", reclaimed.job)
	}
}

func TestPostgresBurnRecoverySchemaProtectsTerminalOwnerAndBatchPair(t *testing.T) {
	db := burnIntegrationDB(t)
	first := newBurnFixture(t, db, Burning)
	second := newBurnFixture(t, db, Burning)
	now := time.Date(2026, 8, 23, 8, 30, 0, 0, time.UTC)
	service := LifecycleService{Repository: Repository{DB: db}, Clock: func() time.Time { return now }}
	_, firstJob, err := service.Abort(context.Background(), first.batchID, first.version, first.userID, "first recovery job")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = service.Abort(context.Background(), second.batchID, second.version, second.userID, "second recovery job"); err != nil {
		t.Fatal(err)
	}

	if _, err = db.Exec(`
		UPDATE burn_recovery_jobs
		SET status='completed',assigned_to=$1,completed_at=clock_timestamp()
		WHERE id=$2`, first.userID, firstJob.ID); err == nil {
		t.Fatal("completed recovery job retained an assigned actor")
	}
	if _, err = db.Exec(`
		INSERT INTO burn_recovery_events(
			recovery_job_id,batch_id,event_type,from_status,to_status,actor_id,details,occurred_at
		) VALUES($1,$2,'claimed','pending','in_progress',$3,'{}',clock_timestamp())`, firstJob.ID, second.batchID, first.userID); err == nil {
		t.Fatal("recovery event accepted a job and batch from different aggregates")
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
	service := LifecycleService{Repository: Repository{DB: db}, Clock: func() time.Time {
		return time.Date(2026, 8, 23, 5, 0, 0, 0, time.UTC)
	}}
	_, _, err := service.Abort(ctx, f.batchID, f.version, f.userID, "forced rollback inspection")
	if err == nil || !strings.Contains(err.Error(), "forced recovery event outage") {
		t.Fatalf("abort error=%v", err)
	}
	var status Status
	var version, jobs, events int64
	if err := db.QueryRowContext(ctx, `SELECT status,version FROM incineration_batches WHERE id=$1`, f.batchID).Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM burn_recovery_jobs WHERE batch_id=$1`, f.batchID).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM burn_events WHERE batch_id=$1`, f.batchID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if status != Burning || version != f.version || jobs != 0 || events != 0 {
		t.Fatalf("partial abort status=%s version=%d jobs=%d events=%d", status, version, jobs, events)
	}
}
