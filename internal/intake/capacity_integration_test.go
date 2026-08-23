package intake

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/vance1852/gofire/internal/platform"
)

type capacityFixture struct {
	db         *sql.DB
	plantID    int64
	contractID int64
	manager    Actor
	admin      Actor
	operators  [3]Actor
	now        time.Time
	service    CapacityService
}

func (f *capacityFixture) futureServiceDayStart(t *testing.T) time.Time {
	t.Helper()
	location, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	local := f.now.In(location).AddDate(0, 0, 1)
	return time.Date(local.Year(), local.Month(), local.Day(), 10, 0, 0, 0, location)
}

func newCapacityFixture(t *testing.T, db *sql.DB, maxDailyGrams int64) *capacityFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	fixture := &capacityFixture{db: db}
	if err := db.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&fixture.now); err != nil {
		t.Fatal(err)
	}
	fixture.now = fixture.now.UTC()
	if err := db.QueryRowContext(ctx, `
		INSERT INTO plants(code,name,timezone) VALUES($1,$2,'America/Los_Angeles') RETURNING id`,
		"CAP-"+suffix, "Capacity Integration "+suffix).Scan(&fixture.plantID); err != nil {
		t.Fatal(err)
	}
	createActor := func(role CapacityRole, label string) Actor {
		var userID int64
		if err := db.QueryRowContext(ctx, `
			INSERT INTO users(plant_id,username,role,password_hash)
			VALUES($1,$2,$3,'test') RETURNING id`, fixture.plantID, "capacity-"+label+"-"+suffix, role).Scan(&userID); err != nil {
			t.Fatal(err)
		}
		return Actor{UserID: userID, PlantID: fixture.plantID, Role: role}
	}
	fixture.manager = createActor(CapacityRoleCompliance, "manager")
	fixture.admin = createActor(CapacityRoleAdmin, "admin")
	for i := range fixture.operators {
		fixture.operators[i] = createActor(CapacityRoleOperator, fmt.Sprintf("operator-%d", i))
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_grams)
		VALUES($1,$2,$3,$4) RETURNING id`,
		fixture.plantID, "Capacity Supplier "+suffix, "CAP-PERMIT-"+suffix, maxDailyGrams).Scan(&fixture.contractID); err != nil {
		t.Fatal(err)
	}
	fixture.service = CapacityService{Repository: PostgresCapacityRepository{DB: db}}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM audit_events WHERE actor_id IN (SELECT id FROM users WHERE plant_id=$1)`, fixture.plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM intake_reservations WHERE plant_id=$1`, fixture.plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM intake_contract_daily_capacity WHERE plant_id=$1`, fixture.plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM intake_capacity_windows WHERE plant_id=$1`, fixture.plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_deliveries WHERE plant_id=$1`, fixture.plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_contracts WHERE id=$1`, fixture.contractID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM users WHERE plant_id=$1`, fixture.plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM plants WHERE id=$1`, fixture.plantID)
	})
	return fixture
}

func (f *capacityFixture) openWindowAt(t *testing.T, start, end time.Time, capacityGrams int64) CapacityWindow {
	t.Helper()
	window, err := f.service.OpenWindow(context.Background(), f.manager, OpenCapacityWindowInput{
		RequestID:     "open-" + uuid.NewString(),
		StartsAt:      start,
		EndsAt:        end,
		CapacityGrams: capacityGrams,
	})
	if err != nil {
		t.Fatal(err)
	}
	return window
}

func (f *capacityFixture) schedule(t *testing.T, actor Actor, input ScheduleCapacityInput) ScheduleCapacityResult {
	t.Helper()
	if input.RequestID == "" {
		input.RequestID = "schedule-" + uuid.NewString()
	}
	result, err := f.service.Schedule(context.Background(), actor, input)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestPostgresCapacityScheduleCreatesDeliveryLedgerAndAudit(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 100_000)
	start := fixture.futureServiceDayStart(t)
	window := fixture.openWindowAt(t, start, start.Add(time.Hour), 80_000)
	scheduleInput := ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID,
		RequestKey: "schedule-one", ExternalRef: "truck-one", Grams: 25_125,
	}
	result := fixture.schedule(t, fixture.operators[0], scheduleInput)
	replay := fixture.schedule(t, fixture.operators[0], scheduleInput)
	if !replay.Replayed || replay.Reservation.ID != result.Reservation.ID || replay.Reservation.DeliveryID != result.Reservation.DeliveryID {
		t.Fatalf("schedule replay=%#v original=%#v", replay, result)
	}
	changed := scheduleInput
	changed.RequestID = "changed-idempotent-request"
	changed.Grams++
	if _, err := fixture.service.Schedule(context.Background(), fixture.operators[0], changed); !errors.Is(err, ErrScheduleIdempotencyConflict) {
		t.Fatalf("changed idempotent request error=%v", err)
	}

	location, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	expectedDate := start.In(location).Format("2006-01-02")
	if formatServiceDate(window.ServiceDate) != expectedDate || window.ServiceTimezone != "America/Los_Angeles" {
		t.Fatalf("window service date=%s timezone=%s", formatServiceDate(window.ServiceDate), window.ServiceTimezone)
	}
	if result.Reservation.PlantID != fixture.plantID || result.Reservation.DeliveryID <= 0 || result.Reservation.ReservedGrams != 25_125 {
		t.Fatalf("reservation=%#v", result.Reservation)
	}

	var deliveryStatus, deliveryDate string
	var deliveryPlant, declaredGrams int64
	if err := db.QueryRow(`
		SELECT plant_id,status,service_date::text,declared_grams
		FROM waste_deliveries WHERE id=$1`, result.Reservation.DeliveryID).Scan(
		&deliveryPlant, &deliveryStatus, &deliveryDate, &declaredGrams,
	); err != nil {
		t.Fatal(err)
	}
	var limitGrams, reservedGrams int64
	if err := db.QueryRow(`
		SELECT limit_grams,reserved_grams FROM intake_contract_daily_capacity
		WHERE plant_id=$1 AND contract_id=$2 AND service_date=$3`,
		fixture.plantID, fixture.contractID, window.ServiceDate).Scan(&limitGrams, &reservedGrams); err != nil {
		t.Fatal(err)
	}
	var audits int
	if err := db.QueryRow(`SELECT count(*) FROM audit_events WHERE actor_id=$1 AND action IN ($2,$3)`,
		fixture.operators[0].UserID, openWindowAuditAction, scheduleAuditAction).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if deliveryPlant != fixture.plantID || deliveryStatus != string(Scheduled) || deliveryDate != expectedDate || declaredGrams != 25_125 {
		t.Fatalf("delivery plant=%d status=%s date=%s grams=%d", deliveryPlant, deliveryStatus, deliveryDate, declaredGrams)
	}
	if limitGrams != 100_000 || reservedGrams != 25_125 || audits != 1 {
		t.Fatalf("ledger limit=%d reserved=%d schedule audits=%d", limitGrams, reservedGrams, audits)
	}
}

func TestPostgresCapacityRejectsOverlapsAndForgedActors(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 100_000)
	start := fixture.futureServiceDayStart(t)
	fixture.openWindowAt(t, start, start.Add(time.Hour), 100_000)
	_, err := fixture.service.OpenWindow(context.Background(), fixture.manager, OpenCapacityWindowInput{
		RequestID: "overlap", StartsAt: start.Add(30 * time.Minute), EndsAt: start.Add(90 * time.Minute), CapacityGrams: 100_000,
	})
	if !errors.Is(err, ErrCapacityWindowConflict) {
		t.Fatalf("overlap error=%v", err)
	}
	fixture.openWindowAt(t, start.Add(time.Hour), start.Add(2*time.Hour), 100_000)

	forged := fixture.manager
	forged.PlantID++
	_, err = fixture.service.OpenWindow(context.Background(), forged, OpenCapacityWindowInput{
		RequestID: "forged", StartsAt: start.Add(3 * time.Hour), EndsAt: start.Add(4 * time.Hour), CapacityGrams: 100_000,
	})
	if !errors.Is(err, ErrCapacityActorNotEligible) {
		t.Fatalf("forged actor error=%v", err)
	}
	_, err = fixture.service.OpenWindow(context.Background(), fixture.operators[0], OpenCapacityWindowInput{
		RequestID: "operator-window", StartsAt: start.Add(3 * time.Hour), EndsAt: start.Add(4 * time.Hour), CapacityGrams: 100_000,
	})
	if !errors.Is(err, ErrCapacityActorNotEligible) {
		t.Fatalf("operator window error=%v", err)
	}
}

func TestPostgresCapacityRejectsWindowAcrossPlantServiceDate(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 100_000)
	location, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	local := fixture.now.In(location).AddDate(0, 0, 1)
	start := time.Date(local.Year(), local.Month(), local.Day(), 23, 30, 0, 0, location)
	_, err = fixture.service.OpenWindow(context.Background(), fixture.manager, OpenCapacityWindowInput{
		RequestID: "cross-service-date", StartsAt: start, EndsAt: start.Add(time.Hour), CapacityGrams: 100_000,
	})
	if !errors.Is(err, ErrCapacityInvalidInput) {
		t.Fatalf("cross-date window error=%v", err)
	}
	endingAtMidnight := fixture.openWindowAt(t, start.Add(-30*time.Minute), start.Add(30*time.Minute), 100_000)
	if formatServiceDate(endingAtMidnight.ServiceDate) != start.Format("2006-01-02") {
		t.Fatalf("midnight-boundary service date=%s", formatServiceDate(endingAtMidnight.ServiceDate))
	}
}

func TestPostgresCapacityCompositeConstraintsRejectCrossPlantRows(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 100_000)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	var foreignPlant, foreignUser, foreignContract, foreignDelivery int64
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES($1,'Foreign') RETURNING id`, "FOREIGN-"+suffix).Scan(&foreignPlant); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'compliance','test') RETURNING id`, foreignPlant, "foreign-"+suffix).Scan(&foreignUser); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_grams) VALUES($1,'Foreign',$2,100000) RETURNING id`, foreignPlant, "FOREIGN-"+suffix).Scan(&foreignContract); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_deliveries WHERE id=$1`, foreignDelivery)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_contracts WHERE id=$1`, foreignContract)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM users WHERE id=$1`, foreignUser)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM plants WHERE id=$1`, foreignPlant)
	})

	start := fixture.futureServiceDayStart(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO intake_capacity_windows(
			plant_id,created_by,starts_at,ends_at,service_date,service_timezone,capacity_grams,reserved_grams
		) VALUES($1,$2,$3,$4,$5,'UTC',1000,0)`,
		fixture.plantID, foreignUser, start, start.Add(time.Hour), start.Format("2006-01-02"))
	if err == nil || !isPostgresCode(err, "23503") {
		t.Fatalf("cross-plant window insert error=%v", err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO waste_deliveries(contract_id,plant_id,external_ref,status,declared_grams)
		VALUES($1,$2,'forged-delivery','scheduled',1000)`, foreignContract, fixture.plantID)
	if err == nil || !isPostgresCode(err, "23503") {
		t.Fatalf("cross-plant delivery insert error=%v", err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO waste_deliveries(contract_id,external_ref,status,declared_grams)
		VALUES($1,'foreign-delivery','accepted',1000) RETURNING id`, foreignContract).Scan(&foreignDelivery); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO incineration_batches(plant_id,delivery_id,furnace_no,status)
		VALUES($1,$2,'FORGED','queued')`, fixture.plantID, foreignDelivery)
	if err == nil || !isPostgresCode(err, "23503") {
		t.Fatalf("cross-plant batch insert error=%v", err)
	}
}

func TestPostgresCapacitySerializesConcurrentLastWindowCapacity(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 200_000)
	start := fixture.futureServiceDayStart(t)
	window := fixture.openWindowAt(t, start, start.Add(time.Hour), 100_000)
	fixture.schedule(t, fixture.operators[0], ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID,
		RequestKey: "capacity-seed", ExternalRef: "seed-truck", Grams: 60_000,
	})

	type request struct {
		actor Actor
		input ScheduleCapacityInput
	}
	requests := []request{
		{fixture.operators[1], ScheduleCapacityInput{RequestID: "capacity-a", WindowID: window.ID, ContractID: fixture.contractID, RequestKey: "last-a", ExternalRef: "last-a", Grams: 40_000}},
		{fixture.operators[2], ScheduleCapacityInput{RequestID: "capacity-b", WindowID: window.ID, ContractID: fixture.contractID, RequestKey: "last-b", ExternalRef: "last-b", Grams: 40_000}},
	}
	startRace := make(chan struct{})
	results := make(chan error, len(requests))
	var ready sync.WaitGroup
	ready.Add(len(requests))
	for _, request := range requests {
		request := request
		go func() {
			ready.Done()
			<-startRace
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, err := fixture.service.Schedule(ctx, request.actor, request.input)
			results <- err
		}()
	}
	ready.Wait()
	close(startRace)

	succeeded, exceeded := 0, 0
	for range requests {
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
	stored, err := fixture.service.Window(context.Background(), fixture.manager, window.ID)
	if err != nil {
		t.Fatal(err)
	}
	if succeeded != 1 || exceeded != 1 || stored.ReservedGrams != 100_000 || stored.RemainingGrams() != 0 {
		t.Fatalf("succeeded=%d exceeded=%d window=%#v", succeeded, exceeded, stored)
	}
}

func TestPostgresCapacityReplaysSuccessfulScheduleAfterWindowClosesOrExpires(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 200_000)
	futureStart := fixture.futureServiceDayStart(t)
	closedWindow := fixture.openWindowAt(t, futureStart, futureStart.Add(time.Hour), 100_000)
	closedInput := ScheduleCapacityInput{
		RequestID: "closed-first", WindowID: closedWindow.ID, ContractID: fixture.contractID,
		RequestKey: "closed-replay", ExternalRef: "closed-replay", Grams: 20_000,
	}
	closedOriginal := fixture.schedule(t, fixture.operators[0], closedInput)
	if _, err := db.Exec(`UPDATE intake_capacity_windows SET status='closed',version=version+1 WHERE id=$1`, closedWindow.ID); err != nil {
		t.Fatal(err)
	}
	closedInput.RequestID = "closed-second"
	closedReplay, err := fixture.service.Schedule(context.Background(), fixture.operators[0], closedInput)
	if err != nil {
		t.Fatal(err)
	}
	if !closedReplay.Replayed || closedReplay.Reservation.ID != closedOriginal.Reservation.ID {
		t.Fatalf("closed replay=%#v original=%#v", closedReplay, closedOriginal)
	}

	location, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	localNow := fixture.now.In(location)
	dayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, location)
	nextDay := dayStart.AddDate(0, 0, 1)
	expiringWindow := fixture.openWindowAt(t, dayStart, nextDay, 100_000)
	expiringInput := ScheduleCapacityInput{
		RequestID: "expiring-first", WindowID: expiringWindow.ID, ContractID: fixture.contractID,
		RequestKey: "expired-replay", ExternalRef: "expired-replay", Grams: 20_000,
	}
	expiringOriginal := fixture.schedule(t, fixture.operators[1], expiringInput)
	if _, err := db.Exec(`
		UPDATE intake_capacity_windows
		SET ends_at=clock_timestamp()-interval '1 microsecond',version=version+1
		WHERE id=$1`, expiringWindow.ID); err != nil {
		t.Fatal(err)
	}
	expiringInput.RequestID = "expiring-second"
	expiredReplay, err := fixture.service.Schedule(context.Background(), fixture.operators[1], expiringInput)
	if err != nil {
		t.Fatal(err)
	}
	if !expiredReplay.Replayed || expiredReplay.Reservation.ID != expiringOriginal.Reservation.ID {
		t.Fatalf("expired replay=%#v original=%#v", expiredReplay, expiringOriginal)
	}
	changed := expiringInput
	changed.Grams++
	if _, err := fixture.service.Schedule(context.Background(), fixture.operators[1], changed); !errors.Is(err, ErrScheduleIdempotencyConflict) {
		t.Fatalf("expired replay conflict error=%v", err)
	}
}

func TestPostgresCapacitySerializesContractDailyLimitAcrossWindows(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 100_000)
	start := fixture.futureServiceDayStart(t)
	windows := []CapacityWindow{
		fixture.openWindowAt(t, start, start.Add(time.Hour), 100_000),
		fixture.openWindowAt(t, start.Add(time.Hour), start.Add(2*time.Hour), 100_000),
	}
	startRace := make(chan struct{})
	results := make(chan error, 2)
	var ready sync.WaitGroup
	for i := range windows {
		ready.Add(1)
		go func(i int) {
			ready.Done()
			<-startRace
			_, err := fixture.service.Schedule(context.Background(), fixture.operators[i], ScheduleCapacityInput{
				RequestID: fmt.Sprintf("daily-%d", i), WindowID: windows[i].ID, ContractID: fixture.contractID,
				RequestKey: fmt.Sprintf("daily-key-%d", i), ExternalRef: fmt.Sprintf("daily-truck-%d", i), Grams: 60_000,
			})
			results <- err
		}(i)
	}
	ready.Wait()
	close(startRace)
	succeeded, exceeded := 0, 0
	for range windows {
		err := <-results
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrContractDailyCapacityExceeded):
			exceeded++
		default:
			t.Fatalf("unexpected daily limit result: %v", err)
		}
	}
	var reserved int64
	if err := db.QueryRow(`SELECT reserved_grams FROM intake_contract_daily_capacity WHERE plant_id=$1 AND contract_id=$2 AND service_date=$3`,
		fixture.plantID, fixture.contractID, windows[0].ServiceDate).Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	if succeeded != 1 || exceeded != 1 || reserved != 60_000 {
		t.Fatalf("succeeded=%d exceeded=%d reserved=%d", succeeded, exceeded, reserved)
	}
}

func TestPostgresCapacityCancellationIsAtomicWithScheduledDelivery(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 100_000)
	start := fixture.futureServiceDayStart(t)
	window := fixture.openWindowAt(t, start, start.Add(time.Hour), 100_000)
	initial := fixture.schedule(t, fixture.operators[0], ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID,
		RequestKey: "cancelled-schedule", ExternalRef: "cancelled-truck", Grams: 50_000,
	})

	cancelInput := CancelCapacityInput{
		RequestID: "cancel-request", ReservationID: initial.Reservation.ID,
		ExpectedVersion: initial.Reservation.Version, RequestKey: "cancel-key",
	}
	if _, err := fixture.service.Cancel(context.Background(), fixture.operators[1], cancelInput); !errors.Is(err, ErrCapacityReservationOwner) {
		t.Fatalf("foreign operator cancellation error=%v", err)
	}
	cancelled, err := fixture.service.Cancel(context.Background(), fixture.admin, cancelInput)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := fixture.service.Cancel(context.Background(), fixture.admin, cancelInput)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Replayed || !replayed.Replayed || cancelled.Reservation.Status != CapacityCancelled {
		t.Fatalf("cancelled=%#v replayed=%#v", cancelled, replayed)
	}
	var deliveryStatus string
	var windowReserved, dailyReserved int64
	if err := db.QueryRow(`SELECT status FROM waste_deliveries WHERE id=$1`, initial.Reservation.DeliveryID).Scan(&deliveryStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT reserved_grams FROM intake_capacity_windows WHERE id=$1`, window.ID).Scan(&windowReserved); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT reserved_grams FROM intake_contract_daily_capacity WHERE plant_id=$1 AND contract_id=$2 AND service_date=$3`,
		fixture.plantID, fixture.contractID, window.ServiceDate).Scan(&dailyReserved); err != nil {
		t.Fatal(err)
	}
	if deliveryStatus != string(Cancelled) || windowReserved != 0 || dailyReserved != 0 {
		t.Fatalf("delivery=%s window=%d daily=%d", deliveryStatus, windowReserved, dailyReserved)
	}

	second := fixture.schedule(t, fixture.operators[0], ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID,
		RequestKey: "replacement-schedule", ExternalRef: "cancelled-truck", Grams: 40_000,
	})
	var deliveryCount int
	if err := db.QueryRow(`SELECT count(*) FROM waste_deliveries WHERE contract_id=$1 AND external_ref='cancelled-truck'`, fixture.contractID).Scan(&deliveryCount); err != nil {
		t.Fatal(err)
	}
	if deliveryCount != 2 {
		t.Fatalf("cancelled external reference was not reissued: count=%d", deliveryCount)
	}
	if _, err := db.Exec(`UPDATE waste_deliveries SET status='arrived',version=version+1,arrived_at=clock_timestamp() WHERE id=$1`, second.Reservation.DeliveryID); err != nil {
		t.Fatal(err)
	}
	_, err = fixture.service.Cancel(context.Background(), fixture.admin, CancelCapacityInput{
		RequestID: "late-cancel", ReservationID: second.Reservation.ID,
		ExpectedVersion: second.Reservation.Version, RequestKey: "late-cancel-key",
	})
	if !errors.Is(err, ErrCapacityDeliveryState) {
		t.Fatalf("late cancellation error=%v", err)
	}
	stored, err := fixture.service.Reservation(context.Background(), fixture.admin, second.Reservation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != CapacityReserved {
		t.Fatalf("late cancellation changed reservation=%#v", stored)
	}
}

func TestPostgresCapacityRollsBackScheduleWhenAuditWriteFails(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 100_000)
	start := fixture.futureServiceDayStart(t)
	window := fixture.openWindowAt(t, start, start.Add(time.Hour), 100_000)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, `
		CREATE OR REPLACE FUNCTION gofire_fail_capacity_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
		  IF NEW.action = 'intake.reservation.schedule' THEN RAISE EXCEPTION 'forced capacity audit outage'; END IF;
		  RETURN NEW;
		END; $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		CREATE TRIGGER gofire_fail_capacity_audit_trigger BEFORE INSERT ON audit_events
		FOR EACH ROW EXECUTE FUNCTION gofire_fail_capacity_audit()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DROP TRIGGER IF EXISTS gofire_fail_capacity_audit_trigger ON audit_events`)
		_, _ = db.ExecContext(cleanupCtx, `DROP FUNCTION IF EXISTS gofire_fail_capacity_audit()`)
	})
	_, err := fixture.service.Schedule(ctx, fixture.operators[0], ScheduleCapacityInput{
		RequestID: "audit-outage", WindowID: window.ID, ContractID: fixture.contractID,
		RequestKey: "audit-outage", ExternalRef: "audit-outage", Grams: 50_000,
	})
	if err == nil || !strings.Contains(err.Error(), "forced capacity audit outage") {
		t.Fatalf("schedule error=%v", err)
	}
	var windowReserved, reservations, deliveries, ledgers int64
	if err := db.QueryRowContext(ctx, `SELECT reserved_grams FROM intake_capacity_windows WHERE id=$1`, window.ID).Scan(&windowReserved); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM intake_reservations WHERE window_id=$1`, window.ID).Scan(&reservations); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM waste_deliveries WHERE plant_id=$1`, fixture.plantID).Scan(&deliveries); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM intake_contract_daily_capacity WHERE plant_id=$1`, fixture.plantID).Scan(&ledgers); err != nil {
		t.Fatal(err)
	}
	if windowReserved != 0 || reservations != 0 || deliveries != 0 || ledgers != 0 {
		t.Fatalf("partial schedule window=%d reservations=%d deliveries=%d ledgers=%d", windowReserved, reservations, deliveries, ledgers)
	}
}

func TestPostgresCapacityConcurrentScheduleAndCancelCompleteWithoutDeadlock(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 200_000)
	start := fixture.futureServiceDayStart(t)
	window := fixture.openWindowAt(t, start, start.Add(time.Hour), 200_000)
	existing := fixture.schedule(t, fixture.operators[0], ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID,
		RequestKey: "existing", ExternalRef: "existing", Grams: 80_000,
	}).Reservation

	startRace := make(chan struct{})
	results := make(chan error, 2)
	go func() {
		<-startRace
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := fixture.service.Schedule(ctx, fixture.operators[1], ScheduleCapacityInput{
			RequestID: "concurrent-schedule", WindowID: window.ID, ContractID: fixture.contractID,
			RequestKey: "concurrent-schedule", ExternalRef: "concurrent-schedule", Grams: 60_000,
		})
		results <- err
	}()
	go func() {
		<-startRace
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := fixture.service.Cancel(ctx, fixture.operators[0], CancelCapacityInput{
			RequestID: "concurrent-cancel", ReservationID: existing.ID,
			ExpectedVersion: existing.Version, RequestKey: "concurrent-cancel",
		})
		results <- err
	}()
	close(startRace)
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Fatalf("concurrent operation %d: %v", i, err)
		}
	}
	var windowReserved, ledgerReserved, activeReservationGrams int64
	if err := db.QueryRow(`SELECT reserved_grams FROM intake_capacity_windows WHERE id=$1`, window.ID).Scan(&windowReserved); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT reserved_grams FROM intake_contract_daily_capacity WHERE plant_id=$1 AND contract_id=$2 AND service_date=$3`,
		fixture.plantID, fixture.contractID, window.ServiceDate).Scan(&ledgerReserved); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COALESCE(sum(reserved_grams),0) FROM intake_reservations WHERE window_id=$1 AND status='reserved'`, window.ID).Scan(&activeReservationGrams); err != nil {
		t.Fatal(err)
	}
	if windowReserved != 60_000 || ledgerReserved != 60_000 || activeReservationGrams != 60_000 {
		t.Fatalf("window=%d ledger=%d active reservations=%d", windowReserved, ledgerReserved, activeReservationGrams)
	}
}

func TestPostgresCapacityReadIsolationUsesTrustedActor(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 100_000)
	start := fixture.futureServiceDayStart(t)
	window := fixture.openWindowAt(t, start, start.Add(time.Hour), 100_000)
	reservation := fixture.schedule(t, fixture.operators[0], ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID,
		RequestKey: "private-reservation", ExternalRef: "private-truck", Grams: 10_000,
	}).Reservation
	if _, err := fixture.service.Reservation(context.Background(), fixture.operators[1], reservation.ID); !errors.Is(err, ErrCapacityReservationNotFound) {
		t.Fatalf("foreign operator read error=%v", err)
	}
	if _, err := fixture.service.Reservation(context.Background(), fixture.manager, reservation.ID); err != nil {
		t.Fatalf("manager read error=%v", err)
	}
	forged := fixture.manager
	forged.Role = CapacityRoleAdmin
	if _, err := fixture.service.Window(context.Background(), forged, window.ID); !errors.Is(err, ErrCapacityActorNotEligible) {
		t.Fatalf("forged role read error=%v", err)
	}
}

func TestPostgresCapacityContextCancellationWhileWaitingForActorLock(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 100_000)
	start := fixture.futureServiceDayStart(t)
	window := fixture.openWindowAt(t, start, start.Add(time.Hour), 100_000)
	locker, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Rollback()
	if _, err := locker.Exec(`SELECT id FROM users WHERE id=$1 FOR UPDATE`, fixture.operators[0].UserID); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err = fixture.service.Schedule(ctx, fixture.operators[0], ScheduleCapacityInput{
		RequestID: "context-cancel", WindowID: window.ID, ContractID: fixture.contractID,
		RequestKey: "context-key", ExternalRef: "context-truck", Grams: 10_000,
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lock wait error=%v", err)
	}
	var reservations int
	if err := db.QueryRow(`SELECT count(*) FROM intake_reservations WHERE window_id=$1`, window.ID).Scan(&reservations); err != nil {
		t.Fatal(err)
	}
	if reservations != 0 {
		t.Fatalf("reservations after cancelled wait=%d", reservations)
	}
}

func TestPostgresCapacityReadsDatabaseClockAfterWindowLock(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 100_000)
	window := fixture.openWindowAt(t, fixture.now.Add(-time.Minute), fixture.now.Add(900*time.Millisecond), 100_000)
	locker, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := locker.Exec(`SELECT id FROM intake_capacity_windows WHERE id=$1 FOR UPDATE`, window.ID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := fixture.service.Schedule(context.Background(), fixture.operators[0], ScheduleCapacityInput{
			RequestID: "cutoff-request", WindowID: window.ID, ContractID: fixture.contractID,
			RequestKey: "cutoff-key", ExternalRef: "cutoff-truck", Grams: 10_000,
		})
		result <- err
	}()
	select {
	case err := <-result:
		_ = locker.Rollback()
		t.Fatalf("schedule did not wait for the window lock: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	time.Sleep(time.Second)
	if err := locker.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrCapacityWindowClosed) {
		t.Fatalf("post-cutoff schedule error=%v", err)
	}
}

func TestPostgresCapacityPersistsAcrossFreshConnectionPool(t *testing.T) {
	db := intakeIntegrationDB(t)
	fixture := newCapacityFixture(t, db, 100_000)
	start := fixture.futureServiceDayStart(t)
	window := fixture.openWindowAt(t, start, start.Add(time.Hour), 75_000)
	scheduled := fixture.schedule(t, fixture.operators[0], ScheduleCapacityInput{
		WindowID: window.ID, ContractID: fixture.contractID,
		RequestKey: "restart-schedule", ExternalRef: "restart-truck", Grams: 35_000,
	})

	reopened, err := sql.Open("postgres", os.Getenv("GOFIRE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	restarted := CapacityService{Repository: PostgresCapacityRepository{DB: reopened}}
	stored, err := restarted.Reservation(context.Background(), fixture.manager, scheduled.Reservation.ID)
	if err != nil {
		t.Fatal(err)
	}
	storedWindow, err := restarted.Window(context.Background(), fixture.manager, window.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != CapacityReserved || stored.ReservedGrams != 35_000 || storedWindow.ReservedGrams != 35_000 {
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
	var applied, tables, constraints, columns int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE version='007_intake_capacity_hardening.sql'`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name='intake_contract_daily_capacity'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_constraint WHERE conname IN (
		'intake_capacity_windows_no_overlap_excl','intake_reservations_window_plant_date_fk',
		'intake_reservations_delivery_binding_fk','waste_deliveries_contract_plant_fk')`).Scan(&constraints); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND (
		(table_name='intake_capacity_windows' AND column_name IN ('capacity_grams','reserved_grams','service_date','service_timezone')) OR
		(table_name='intake_reservations' AND column_name IN ('plant_id','delivery_id','service_date','reserved_grams'))
	)`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if applied != 1 || tables != 1 || constraints != 4 || columns != 8 {
		t.Fatalf("applied=%d tables=%d constraints=%d columns=%d", applied, tables, constraints, columns)
	}
}

func TestPostgresIntakeCapacityUpgradeRejectsHistoricalOverlapWithoutPartialDDL(t *testing.T) {
	admin := intakeIntegrationDB(t)
	schema := "gofire_capacity_upgrade_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = admin.ExecContext(cleanupCtx, `DROP SCHEMA IF EXISTS `+pq.QuoteIdentifier(schema)+` CASCADE`)
	})
	dsn, err := capacitySchemaDSN(os.Getenv("GOFIRE_TEST_DATABASE_URL"), schema)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, name := range []string{"001_init.sql", "005_intake_capacity.sql"} {
		content, readErr := os.ReadFile(filepath.Join("..", "..", "migrations", name))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, execErr := db.ExecContext(ctx, string(content)); execErr != nil {
			t.Fatalf("apply %s: %v", name, execErr)
		}
	}
	var plantID, userID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES('UPGRADE','Upgrade') RETURNING id`).Scan(&plantID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,'upgrade','compliance','test') RETURNING id`, plantID).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC().Add(time.Hour)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO intake_capacity_windows(plant_id,created_by,starts_at,ends_at,capacity_kg)
		VALUES($1,$2,$3,$4,100),($1,$2,$5,$6,100)`,
		plantID, userID, start, start.Add(time.Hour), start.Add(30*time.Minute), start.Add(90*time.Minute)); err != nil {
		t.Fatal(err)
	}
	hardening, err := os.ReadFile(filepath.Join("..", "..", "migrations", "007_intake_capacity_hardening.sql"))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, migrationErr := tx.ExecContext(ctx, string(hardening))
	_ = tx.Rollback()
	if migrationErr == nil || !strings.Contains(migrationErr.Error(), "overlap") {
		t.Fatalf("migration error=%v", migrationErr)
	}
	var oldColumns, newColumns, windows int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema=$1 AND table_name='intake_capacity_windows' AND column_name='capacity_kg'`, schema).Scan(&oldColumns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema=$1 AND table_name='intake_capacity_windows' AND column_name='capacity_grams'`, schema).Scan(&newColumns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM intake_capacity_windows`).Scan(&windows); err != nil {
		t.Fatal(err)
	}
	if oldColumns != 1 || newColumns != 0 || windows != 2 {
		t.Fatalf("old columns=%d new columns=%d windows=%d", oldColumns, newColumns, windows)
	}
}

func TestPostgresIntakeCapacityUpgradeBindsCompatibleHistoricalDelivery(t *testing.T) {
	admin := intakeIntegrationDB(t)
	schema := "gofire_capacity_binding_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = admin.ExecContext(cleanupCtx, `DROP SCHEMA IF EXISTS `+pq.QuoteIdentifier(schema)+` CASCADE`)
	})
	dsn, err := capacitySchemaDSN(os.Getenv("GOFIRE_TEST_DATABASE_URL"), schema)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, name := range []string{"001_init.sql", "005_intake_capacity.sql"} {
		content, readErr := os.ReadFile(filepath.Join("..", "..", "migrations", name))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, execErr := db.ExecContext(ctx, string(content)); execErr != nil {
			t.Fatalf("apply %s: %v", name, execErr)
		}
	}

	var plantID, userID, contractID, deliveryID, windowID, reservationID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name,timezone) VALUES('BIND','Binding','Asia/Shanghai') RETURNING id`).Scan(&plantID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO users(plant_id,username,role,password_hash)
		VALUES($1,'binding-user','operator','test') RETURNING id`, plantID).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	// These kg columns intentionally exercise the schema produced by historical
	// migrations 001 and 005 before migration 007 makes grams authoritative.
	if err := db.QueryRowContext(ctx, `
		INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_kg)
		VALUES($1,'Binding Supplier','BIND-PERMIT',100) RETURNING id`, plantID).Scan(&contractID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO waste_deliveries(contract_id,external_ref,status,declared_kg)
		VALUES($1,'binding-truck','scheduled',25) RETURNING id`, contractID).Scan(&deliveryID); err != nil {
		t.Fatal(err)
	}
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	local := time.Now().In(location).AddDate(0, 0, 1)
	windowStart := time.Date(local.Year(), local.Month(), local.Day(), 10, 0, 0, 0, location)
	if err := db.QueryRowContext(ctx, `
		INSERT INTO intake_capacity_windows(
			plant_id,created_by,starts_at,ends_at,capacity_kg,reserved_kg
		) VALUES($1,$2,$3,$4,100,25) RETURNING id`,
		plantID, userID, windowStart, windowStart.Add(time.Hour)).Scan(&windowID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO intake_reservations(
			window_id,contract_id,owner_id,request_key,external_ref,reserved_kg
		) VALUES($1,$2,$3,'binding-request','binding-truck',25) RETURNING id`,
		windowID, contractID, userID).Scan(&reservationID); err != nil {
		t.Fatal(err)
	}
	hardening, err := os.ReadFile(filepath.Join("..", "..", "migrations", "007_intake_capacity_hardening.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, string(hardening)); err != nil {
		t.Fatal(err)
	}

	var boundDelivery, reservationGrams, reservationPlant int64
	var serviceDate string
	if err := db.QueryRowContext(ctx, `
		SELECT delivery_id,reserved_grams,plant_id,service_date::text
		FROM intake_reservations WHERE id=$1`, reservationID).Scan(
		&boundDelivery, &reservationGrams, &reservationPlant, &serviceDate,
	); err != nil {
		t.Fatal(err)
	}
	var deliveries, deliveryGrams, ledgerGrams int64
	if err := db.QueryRowContext(ctx, `SELECT count(*),min(declared_grams) FROM waste_deliveries WHERE contract_id=$1 AND external_ref='binding-truck'`, contractID).Scan(&deliveries, &deliveryGrams); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT reserved_grams FROM intake_contract_daily_capacity
		WHERE plant_id=$1 AND contract_id=$2 AND service_date=$3`, plantID, contractID, serviceDate).Scan(&ledgerGrams); err != nil {
		t.Fatal(err)
	}
	if boundDelivery != deliveryID || deliveries != 1 || reservationGrams != 25_000 || deliveryGrams != 25_000 || ledgerGrams != 25_000 || reservationPlant != plantID {
		t.Fatalf("bound=%d original=%d deliveries=%d reservation grams=%d delivery grams=%d ledger=%d plant=%d", boundDelivery, deliveryID, deliveries, reservationGrams, deliveryGrams, ledgerGrams, reservationPlant)
	}
}

func TestIntakeCapacityMigrationCopiesMatch(t *testing.T) {
	rootCopy, err := os.ReadFile(filepath.Join("..", "..", "migrations", "007_intake_capacity_hardening.sql"))
	if err != nil {
		t.Fatal(err)
	}
	embeddedCopy, err := os.ReadFile(filepath.Join("..", "platform", "migrations", "007_intake_capacity_hardening.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rootCopy, embeddedCopy) {
		t.Fatal("root and embedded intake capacity migrations differ")
	}
}

func capacitySchemaDSN(dsn, schema string) (string, error) {
	if !strings.Contains(dsn, "://") {
		return strings.TrimSpace(dsn) + " search_path=" + schema, nil
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func isPostgresCode(err error, code string) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && string(pqErr.Code) == code
}
