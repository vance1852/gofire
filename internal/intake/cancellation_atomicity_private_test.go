package intake

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/platform"
)

func TestCancellationFailureDoesNotPartiallyCancelDelivery(t *testing.T) {
	dsn := os.Getenv("GOFIRE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("GOFIRE_TEST_DATABASE_URL is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := platform.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}

	suffix := time.Now().UTC().Format("20060102150405.000000000")
	var plantID, operatorID, complianceID, contractID int64
	if err := db.QueryRowContext(ctx, `
		INSERT INTO plants(code,name,timezone) VALUES($1,$2,'Asia/Shanghai') RETURNING id`,
		"ATOMIC-CANCEL-"+suffix, "Atomic cancellation plant").Scan(&plantID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'operator','test') RETURNING id`,
		plantID, "atomic-operator-"+suffix).Scan(&operatorID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'compliance','test') RETURNING id`,
		plantID, "atomic-compliance-"+suffix).Scan(&complianceID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_grams)
		VALUES($1,$2,$3,100000) RETURNING id`,
		plantID, "Atomic supplier", "ATOMIC-"+suffix).Scan(&contractID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DROP TRIGGER IF EXISTS gofire_fail_cancel_audit_trigger ON audit_events`)
		_, _ = db.ExecContext(cleanupCtx, `DROP FUNCTION IF EXISTS gofire_fail_cancel_audit()`)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM audit_events WHERE actor_id IN ($1,$2)`, operatorID, complianceID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM intake_reservations WHERE plant_id=$1`, plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM intake_contract_daily_capacity WHERE plant_id=$1`, plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM intake_capacity_windows WHERE plant_id=$1`, plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_deliveries WHERE plant_id=$1`, plantID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_contracts WHERE id=$1`, contractID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM users WHERE id IN ($1,$2)`, operatorID, complianceID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM plants WHERE id=$1`, plantID)
	})

	service := CapacityService{Repository: PostgresCapacityRepository{DB: db}}
	operator := Actor{UserID: operatorID, PlantID: plantID, Role: CapacityRoleOperator}
	compliance := Actor{UserID: complianceID, PlantID: plantID, Role: CapacityRoleCompliance}
	start := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	window, err := service.OpenWindow(ctx, compliance, OpenCapacityWindowInput{
		RequestID: "atomic-open-" + suffix, StartsAt: start, EndsAt: start.Add(time.Hour), CapacityGrams: 100000,
	})
	if err != nil {
		t.Fatal(err)
	}
	scheduled, err := service.Schedule(ctx, operator, ScheduleCapacityInput{
		RequestID: "atomic-schedule-" + suffix, RequestKey: "atomic-request-" + suffix,
		ExternalRef: "atomic-truck-" + suffix, WindowID: window.ID, ContractID: contractID, Grams: 40000,
	})
	if err != nil {
		t.Fatal(err)
	}
	cancelInput := CancelCapacityInput{
		RequestID: "atomic-cancel-" + suffix, RequestKey: "atomic-cancel-key-" + suffix,
		ReservationID: scheduled.Reservation.ID, ExpectedVersion: scheduled.Reservation.Version,
	}

	if _, err := db.ExecContext(ctx, `
		DROP TRIGGER IF EXISTS gofire_fail_cancel_audit_trigger ON audit_events;
		DROP FUNCTION IF EXISTS gofire_fail_cancel_audit();
		CREATE OR REPLACE FUNCTION gofire_fail_cancel_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.action = 'intake.reservation.cancel' THEN
				RAISE EXCEPTION 'forced cancellation audit outage';
			END IF;
			RETURN NEW;
		END; $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		CREATE TRIGGER gofire_fail_cancel_audit_trigger BEFORE INSERT ON audit_events
		FOR EACH ROW EXECUTE FUNCTION gofire_fail_cancel_audit()`); err != nil {
		t.Fatal(err)
	}

	if _, err := service.Cancel(ctx, operator, cancelInput); err == nil {
		t.Fatal("cancellation unexpectedly succeeded while its audit write was failing")
	}
	var deliveryStatus, reservationStatus string
	var windowReserved, dailyReserved int64
	readState := func() {
		t.Helper()
		if err := db.QueryRowContext(ctx, `SELECT status FROM waste_deliveries WHERE id=$1`, scheduled.Reservation.DeliveryID).Scan(&deliveryStatus); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, `SELECT status FROM intake_reservations WHERE id=$1`, scheduled.Reservation.ID).Scan(&reservationStatus); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, `SELECT reserved_grams FROM intake_capacity_windows WHERE id=$1`, window.ID).Scan(&windowReserved); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, `
			SELECT reserved_grams FROM intake_contract_daily_capacity
			WHERE plant_id=$1 AND contract_id=$2 AND service_date=$3`,
			plantID, contractID, window.ServiceDate).Scan(&dailyReserved); err != nil {
			t.Fatal(err)
		}
	}
	readState()
	if deliveryStatus != string(Scheduled) || reservationStatus != string(CapacityReserved) || windowReserved != 40000 || dailyReserved != 40000 {
		t.Fatalf("failed cancellation partially committed delivery=%s reservation=%s window=%d daily=%d", deliveryStatus, reservationStatus, windowReserved, dailyReserved)
	}

	if _, err := db.ExecContext(ctx, `DROP TRIGGER gofire_fail_cancel_audit_trigger ON audit_events`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DROP FUNCTION gofire_fail_cancel_audit()`); err != nil {
		t.Fatal(err)
	}
	result, err := service.Cancel(ctx, operator, cancelInput)
	if err != nil {
		t.Fatalf("retry cancellation: %v", err)
	}
	if result.Replayed || result.Reservation.Status != CapacityCancelled {
		t.Fatalf("retry result=%#v", result)
	}
	readState()
	if deliveryStatus != string(Cancelled) || reservationStatus != string(CapacityCancelled) || windowReserved != 0 || dailyReserved != 0 {
		t.Fatalf("successful cancellation left inconsistent state delivery=%s reservation=%s window=%d daily=%d", deliveryStatus, reservationStatus, windowReserved, dailyReserved)
	}
}
