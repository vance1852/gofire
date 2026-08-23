package intake

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/platform"
)

type capacityFixture struct {
	db         *sql.DB
	plantID    int64
	contractID int64
	owners     [3]int64
	now        time.Time
	service    CapacityService
}

func newCapacityFixture(t *testing.T, db *sql.DB) *capacityFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	suffix := strings.NewReplacer(".", "", ":", "", "-", "").Replace(time.Now().UTC().Format("20060102150405.000000000"))
	fixture := &capacityFixture{db: db, now: time.Now().UTC().Truncate(time.Microsecond)}
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES($1,$2) RETURNING id`, "CAP-"+suffix, "Capacity Integration "+suffix).Scan(&fixture.plantID); err != nil {
		t.Fatal(err)
	}
	for i := range fixture.owners {
		username := fmt.Sprintf("capacity-%s-%d", suffix, i)
		if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'operator','test') RETURNING id`, fixture.plantID, username).Scan(&fixture.owners[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_kg)
		VALUES($1,$2,$3,1000) RETURNING id`, fixture.plantID, "Capacity Supplier "+suffix, "CAP-PERMIT-"+suffix).Scan(&fixture.contractID); err != nil {
		t.Fatal(err)
	}
	fixture.service = CapacityService{
		Repository: PostgresCapacityRepository{DB: db},
		Clock:      func() time.Time { return fixture.now },
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM intake_reservations WHERE window_id IN (SELECT id FROM intake_capacity_windows WHERE plant_id=$1)`, fixture.plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM intake_capacity_windows WHERE plant_id=$1`, fixture.plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_contracts WHERE id=$1`, fixture.contractID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM users WHERE plant_id=$1`, fixture.plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM plants WHERE id=$1`, fixture.plantID)
	})
	return fixture
}

func (f *capacityFixture) openWindow(t *testing.T, capacityKG float64) CapacityWindow {
	t.Helper()
	window, err := f.service.OpenWindow(context.Background(), OpenCapacityWindowInput{
		PlantID:    f.plantID,
		CreatedBy:  f.owners[0],
		StartsAt:   f.now.Add(time.Hour),
		EndsAt:     f.now.Add(2 * time.Hour),
		CapacityKG: capacityKG,
	})
	if err != nil {
		t.Fatal(err)
	}
	return window
}

func (f *capacityFixture) schedule(t *testing.T, input ScheduleCapacityInput) ScheduleCapacityResult {
	t.Helper()
	result, err := f.service.Schedule(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestPostgresCapacitySerializesConcurrentLastCapacity(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db)
	window := fixture.openWindow(t, 100)
	fixture.schedule(t, ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID, OwnerID: fixture.owners[0],
		RequestKey: "capacity-seed", ExternalRef: "seed-truck", Kilograms: 60,
	})

	inputs := []ScheduleCapacityInput{
		{WindowID: window.ID, ContractID: fixture.contractID, OwnerID: fixture.owners[1], RequestKey: "last-capacity-a", ExternalRef: "last-truck-a", Kilograms: 40},
		{WindowID: window.ID, ContractID: fixture.contractID, OwnerID: fixture.owners[2], RequestKey: "last-capacity-b", ExternalRef: "last-truck-b", Kilograms: 40},
	}
	start := make(chan struct{})
	results := make(chan error, len(inputs))
	var ready sync.WaitGroup
	ready.Add(len(inputs))
	for _, input := range inputs {
		input := input
		go func() {
			ready.Done()
			<-start
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, err := fixture.service.Schedule(ctx, input)
			results <- err
		}()
	}
	ready.Wait()
	close(start)

	succeeded, exceeded := 0, 0
	for range inputs {
		err := <-results
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrCapacityExceeded):
			exceeded++
		default:
			t.Fatalf("unexpected concurrent result: %v", err)
		}
	}
	if succeeded != 1 || exceeded != 1 {
		t.Fatalf("succeeded=%d exceeded=%d", succeeded, exceeded)
	}
	storedWindow, err := fixture.service.Window(context.Background(), window.ID)
	if err != nil {
		t.Fatal(err)
	}
	if storedWindow.ReservedKG != 100 || storedWindow.RemainingKG() != 0 {
		t.Fatalf("window=%#v", storedWindow)
	}
	var active int
	if err := db.QueryRow(`SELECT count(*) FROM intake_reservations WHERE window_id=$1 AND status='reserved'`, window.ID).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != 2 {
		t.Fatalf("active reservations=%d", active)
	}
}

func TestPostgresCapacityCancellationReleasesAndAllowsReschedule(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db)
	window := fixture.openWindow(t, 100)
	schedule := ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID, OwnerID: fixture.owners[0],
		RequestKey: "initial-schedule", ExternalRef: "returning-truck", Kilograms: 100,
	}
	initial := fixture.schedule(t, schedule)
	replay := fixture.schedule(t, schedule)
	if !replay.Replayed || replay.Reservation.ID != initial.Reservation.ID {
		t.Fatalf("schedule replay=%#v", replay)
	}

	changed := schedule
	changed.Kilograms = 99
	if _, err := fixture.service.Schedule(context.Background(), changed); !errors.Is(err, ErrScheduleIdempotencyConflict) {
		t.Fatalf("changed schedule error=%v", err)
	}
	cancelInput := CancelCapacityInput{
		ReservationID: initial.Reservation.ID,
		OwnerID:       fixture.owners[0], ExpectedVersion: initial.Reservation.Version, RequestKey: "cancel-initial",
	}
	cancelled, err := fixture.service.Cancel(context.Background(), cancelInput)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Replayed || cancelled.Reservation.Status != CapacityCancelled || cancelled.Reservation.Version != initial.Reservation.Version+1 {
		t.Fatalf("cancellation=%#v", cancelled)
	}
	cancelReplay, err := fixture.service.Cancel(context.Background(), cancelInput)
	if err != nil {
		t.Fatal(err)
	}
	if !cancelReplay.Replayed || cancelReplay.Reservation.ID != initial.Reservation.ID {
		t.Fatalf("cancel replay=%#v", cancelReplay)
	}

	afterCancel, err := fixture.service.Window(context.Background(), window.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterCancel.ReservedKG != 0 {
		t.Fatalf("reserved after cancellation=%v", afterCancel.ReservedKG)
	}
	rescheduled := fixture.schedule(t, ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID, OwnerID: fixture.owners[0],
		RequestKey: "replacement-schedule", ExternalRef: schedule.ExternalRef, Kilograms: 100,
	})
	if rescheduled.Reservation.ID == initial.Reservation.ID || rescheduled.Reservation.Status != CapacityReserved {
		t.Fatalf("rescheduled=%#v", rescheduled)
	}
	if _, err := fixture.service.Cancel(context.Background(), CancelCapacityInput{
		ReservationID: initial.Reservation.ID, OwnerID: fixture.owners[0],
		ExpectedVersion: initial.Reservation.Version, RequestKey: "different-cancel",
	}); !errors.Is(err, ErrCapacityReservationState) {
		t.Fatalf("second cancellation error=%v", err)
	}
}

func TestPostgresCapacityRejectsStaleVersionAndForeignOwner(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db)
	window := fixture.openWindow(t, 100)
	scheduled := fixture.schedule(t, ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID, OwnerID: fixture.owners[0],
		RequestKey: "owned-schedule", ExternalRef: "owned-truck", Kilograms: 40,
	})
	if _, err := fixture.service.Cancel(context.Background(), CancelCapacityInput{
		ReservationID: scheduled.Reservation.ID, OwnerID: fixture.owners[0],
		ExpectedVersion: scheduled.Reservation.Version + 1, RequestKey: "stale-cancel",
	}); !errors.Is(err, ErrCapacityReservationVersion) {
		t.Fatalf("stale cancellation error=%v", err)
	}
	if _, err := fixture.service.Cancel(context.Background(), CancelCapacityInput{
		ReservationID: scheduled.Reservation.ID, OwnerID: fixture.owners[1],
		ExpectedVersion: scheduled.Reservation.Version, RequestKey: "foreign-cancel",
	}); !errors.Is(err, ErrCapacityReservationOwner) {
		t.Fatalf("foreign cancellation error=%v", err)
	}
	stored, err := fixture.service.Reservation(context.Background(), scheduled.Reservation.ID)
	if err != nil {
		t.Fatal(err)
	}
	storedWindow, err := fixture.service.Window(context.Background(), window.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != CapacityReserved || stored.Version != scheduled.Reservation.Version || storedWindow.ReservedKG != 40 {
		t.Fatalf("reservation=%#v window=%#v", stored, storedWindow)
	}
}

func TestPostgresCapacityPersistsAcrossFreshConnectionPool(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db)
	window := fixture.openWindow(t, 75)
	scheduled := fixture.schedule(t, ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID, OwnerID: fixture.owners[0],
		RequestKey: "restart-schedule", ExternalRef: "restart-truck", Kilograms: 35,
	})

	dsn := os.Getenv("GOFIRE_TEST_DATABASE_URL")
	reopened, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := reopened.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	restarted := CapacityService{Repository: PostgresCapacityRepository{DB: reopened}}
	stored, err := restarted.Reservation(ctx, scheduled.Reservation.ID)
	if err != nil {
		t.Fatal(err)
	}
	storedWindow, err := restarted.Window(ctx, window.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != CapacityReserved || stored.ReservedKG != 35 || storedWindow.ReservedKG != 35 {
		t.Fatalf("reservation=%#v window=%#v", stored, storedWindow)
	}
}

func TestPostgresIntakeCapacityMigrationIsRepeatable(t *testing.T) {
	db := intakeIntegrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := platform.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := platform.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	var applied, tables, constraints, indexes int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE version='005_intake_capacity.sql'`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN ('intake_capacity_windows','intake_reservations')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_constraint WHERE conname IN ('intake_capacity_windows_plant_interval_uk','intake_reservations_owner_request_uk','intake_reservations_cancellation_ck')`).Scan(&constraints); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_indexes WHERE schemaname='public' AND indexname IN ('intake_reservations_active_external_uidx','intake_reservations_owner_cancel_request_uidx')`).Scan(&indexes); err != nil {
		t.Fatal(err)
	}
	if applied != 1 || tables != 2 || constraints != 3 || indexes != 2 {
		t.Fatalf("applied=%d tables=%d constraints=%d indexes=%d", applied, tables, constraints, indexes)
	}
}
