package ash

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/platform"
	"github.com/vance1852/gofire/internal/repository"
	workerpkg "github.com/vance1852/gofire/internal/worker"
	"os"
	"testing"
	"time"
)

func ashIntegrationDB(t *testing.T) *sql.DB {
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
	if err = platform.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}

type ashFixture struct {
	plantID, contractID, deliveryID, batchID int64
}

func createAshFixture(t *testing.T, db *sql.DB) ashFixture {
	t.Helper()
	ctx := context.Background()
	suffix := uuid.NewString()
	var f ashFixture
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES($1,$2) RETURNING id`, "ASH-"+suffix, "Ash integration plant").Scan(&f.plantID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_grams) VALUES($1,'integration supplier',$2,10000000) RETURNING id`, f.plantID, "PERMIT-"+suffix).Scan(&f.contractID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_deliveries(contract_id,external_ref,status,declared_grams) VALUES($1,$2,'accepted',1000000) RETURNING id`, f.contractID, "DELIVERY-"+suffix).Scan(&f.deliveryID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO incineration_batches(plant_id,delivery_id,furnace_no,status) VALUES($1,$2,'F-1','completed') RETURNING id`, f.plantID, f.deliveryID).Scan(&f.batchID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM worker_jobs WHERE kind=$1 AND aggregate_id IN (SELECT id FROM ash_lots WHERE batch_id=$2)`, StabilizationJobKind, f.batchID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM stabilization_runs WHERE ash_lot_id IN (SELECT id FROM ash_lots WHERE batch_id=$1)`, f.batchID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM ash_lots WHERE batch_id=$1`, f.batchID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM incineration_batches WHERE id=$1`, f.batchID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_deliveries WHERE id=$1`, f.deliveryID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_contracts WHERE id=$1`, f.contractID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM plants WHERE id=$1`, f.plantID)
	})
	return f
}

func TestPostgresStabilizationWorkerLifecycle(t *testing.T) {
	db := ashIntegrationDB(t)
	fixture := createAshFixture(t, db)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := &Repository{DB: db}
	jobs := repository.Jobs{DB: db}
	base := time.Now().UTC().Add(-time.Minute)

	retryLot, err := store.Create(ctx, fixture.batchID, "fly", 120)
	if err != nil {
		t.Fatal(err)
	}
	service := StabilizationService{Store: store, Clock: func() time.Time { return base }}
	if _, err = service.Queue(ctx, retryLot); err != nil {
		t.Fatal(err)
	}
	assertAshState(t, db, retryLot, "stabilizing", "queued", "queued", 0)

	clockNow := base.Add(100 * time.Millisecond)
	handler := StabilizationHandler{
		Store:       store,
		MaxAttempts: 2,
		Clock:       func() time.Time { return clockNow },
		Stabilizer: StabilizerFunc(func(_ context.Context, lotID int64, attempt int) error {
			if lotID == retryLot && attempt == 2 {
				return nil
			}
			return fmt.Errorf("stabilization quality target not reached")
		}),
	}
	w := workerpkg.Worker{
		Jobs:      jobs,
		Kind:      StabilizationJobKind,
		Lease:     time.Minute,
		Handler:   handler.Handle,
		Finalizer: handler.Finalize,
		RetryBase: time.Second,
		RetryMax:  time.Minute,
		Clock:     func() time.Time { return clockNow },
	}
	if processed, runErr := w.RunOnce(ctx); runErr != nil || !processed {
		t.Fatalf("first attempt processed=%v err=%v", processed, runErr)
	}
	assertAshState(t, db, retryLot, "stabilizing", "failed", "retryable", 1)
	if processed, runErr := w.RunOnce(ctx); runErr != nil || processed {
		t.Fatalf("job ignored backoff processed=%v err=%v", processed, runErr)
	}
	if _, err = db.ExecContext(ctx, `UPDATE worker_jobs SET available_at=clock_timestamp()-interval '1 second' WHERE kind=$1 AND aggregate_id=$2`, StabilizationJobKind, retryLot); err != nil {
		t.Fatal(err)
	}
	clockNow = base.Add(2*time.Second + 100*time.Millisecond)
	if processed, runErr := w.RunOnce(ctx); runErr != nil || !processed {
		t.Fatalf("second attempt processed=%v err=%v", processed, runErr)
	}
	assertAshState(t, db, retryLot, "released", "passed", "succeeded", 2)

	quarantineLot, err := store.Create(ctx, fixture.batchID, "bottom", 250)
	if err != nil {
		t.Fatal(err)
	}
	service.Clock = func() time.Time { return base.Add(10 * time.Second) }
	if _, err = service.Queue(ctx, quarantineLot); err != nil {
		t.Fatal(err)
	}
	clockNow = base.Add(10*time.Second + 100*time.Millisecond)
	if _, err = w.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE worker_jobs SET available_at=clock_timestamp()-interval '1 second' WHERE kind=$1 AND aggregate_id=$2`, StabilizationJobKind, quarantineLot); err != nil {
		t.Fatal(err)
	}
	clockNow = base.Add(12*time.Second + 100*time.Millisecond)
	if _, err = w.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	assertAshState(t, db, quarantineLot, "quarantined", "failed", "failed", 2)

	staleLot, err := store.Create(ctx, fixture.batchID, "fly", 90)
	if err != nil {
		t.Fatal(err)
	}
	service.Clock = func() time.Time { return base.Add(20 * time.Second) }
	if _, err = service.Queue(ctx, staleLot); err != nil {
		t.Fatal(err)
	}
	staleJob, err := jobs.ClaimKind(ctx, StabilizationJobKind, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.BeginStabilizationAttempt(ctx, staleJob, base.Add(20*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE worker_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, staleJob.ID); err != nil {
		t.Fatal(err)
	}
	newJob, err := jobs.ClaimKind(ctx, StabilizationJobKind, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.BeginStabilizationAttempt(ctx, newJob, base.Add(22*time.Second)); err != nil {
		t.Fatal(err)
	}
	err = store.FinalizeStabilization(ctx, staleJob, nil, base.Add(22*time.Second), time.Second)
	if !errors.Is(err, repository.ErrLeaseLost) {
		t.Fatalf("stale lease finalized after reclaim: %v", err)
	}
	assertAshState(t, db, staleLot, "stabilizing", "running", "leased", 2)
	if err = store.FinalizeStabilization(ctx, newJob, nil, base.Add(22*time.Second+time.Millisecond), time.Second); err != nil {
		t.Fatal(err)
	}
	assertAshState(t, db, staleLot, "released", "passed", "succeeded", 2)

	conflictLot, err := store.Create(ctx, fixture.batchID, "bottom", 80)
	if err != nil {
		t.Fatal(err)
	}
	if err = jobs.Enqueue(ctx, StabilizationJobKind, conflictLot, base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	service.Clock = func() time.Time { return base.Add(30 * time.Second) }
	if _, err = service.Queue(ctx, conflictLot); !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("duplicate worker job did not abort queue transaction: %v", err)
	}
	var conflictStatus string
	var runCount int
	if err = db.QueryRowContext(ctx, `SELECT status FROM ash_lots WHERE id=$1`, conflictLot).Scan(&conflictStatus); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM stabilization_runs WHERE ash_lot_id=$1`, conflictLot).Scan(&runCount); err != nil {
		t.Fatal(err)
	}
	if conflictStatus != "created" || runCount != 0 {
		t.Fatalf("queue transaction leaked state: lot=%s runs=%d", conflictStatus, runCount)
	}
}

func assertAshState(t *testing.T, db *sql.DB, lotID int64, lotWant, runWant, jobWant string, attemptWant int) {
	t.Helper()
	ctx := context.Background()
	var lotStatus, runStatus, jobStatus string
	var attempt int
	if err := db.QueryRowContext(ctx, `SELECT status FROM ash_lots WHERE id=$1`, lotID).Scan(&lotStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT status,attempt FROM stabilization_runs WHERE ash_lot_id=$1 ORDER BY attempt DESC,id DESC LIMIT 1`, lotID).Scan(&runStatus, &attempt); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT status FROM worker_jobs WHERE kind=$1 AND aggregate_id=$2`, StabilizationJobKind, lotID).Scan(&jobStatus); err != nil {
		t.Fatal(err)
	}
	if lotStatus != lotWant || runStatus != runWant || jobStatus != jobWant || attempt != attemptWant {
		t.Fatalf("lot=%s run=%s job=%s attempt=%d; want %s/%s/%s/%d", lotStatus, runStatus, jobStatus, attempt, lotWant, runWant, jobWant, attemptWant)
	}
}
