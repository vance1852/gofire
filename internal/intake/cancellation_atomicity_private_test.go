package intake

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
	suffix := fmt.Sprintf("atomic-cancel-%d", time.Now().UnixNano())
	var plantID, userID, managerID, contractID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name,timezone) VALUES($1,$2,'Asia/Shanghai') RETURNING id`, suffix, suffix).Scan(&plantID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'operator','test') RETURNING id`, plantID, suffix).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'compliance','test') RETURNING id`, plantID, suffix+"-manager").Scan(&managerID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_grams) VALUES($1,$2,$3,100000) RETURNING id`, plantID, suffix, suffix).Scan(&contractID); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup, `DELETE FROM audit_events WHERE actor_id=$1`, userID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM intake_reservations WHERE plant_id=$1`, plantID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM intake_contract_daily_capacity WHERE plant_id=$1`, plantID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM intake_capacity_windows WHERE plant_id=$1`, plantID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM waste_deliveries WHERE plant_id=$1`, plantID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM waste_contracts WHERE id=$1`, contractID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM users WHERE id=$1`, userID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM users WHERE id=$1`, managerID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM plants WHERE id=$1`, plantID)
	}()
	service := CapacityService{Repository: PostgresCapacityRepository{DB: db}}
	actor := Actor{UserID: userID, PlantID: plantID, Role: CapacityRoleOperator}
	manager := Actor{UserID: managerID, PlantID: plantID, Role: CapacityRoleCompliance}
	start := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	window, err := service.OpenWindow(ctx, manager, OpenCapacityWindowInput{
		RequestID: "private-open-" + suffix, StartsAt: start, EndsAt: start.Add(time.Hour), CapacityGrams: 100000,
	})
	if err != nil {
		t.Fatal(err)
	}
	scheduled, err := service.Schedule(ctx, actor, ScheduleCapacityInput{
		RequestID: "private-schedule-" + suffix, RequestKey: "private-request-" + suffix,
		ExternalRef: "private-truck-" + suffix, WindowID: window.ID, ContractID: contractID, Grams: 40000,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Cancel(ctx, actor, CancelCapacityInput{
		RequestID: "private-cancel-" + suffix, RequestKey: "private-cancel-key-" + suffix,
		ReservationID: scheduled.Reservation.ID, ExpectedVersion: scheduled.Reservation.Version,
	})
	if err == nil || !errors.Is(err, ErrCapacityDeliveryState) {
		t.Fatalf("cancellation error=%v, want delivery state conflict", err)
	}
	var deliveryStatus, reservationStatus string
	var windowReserved, dailyReserved int64
	if err := db.QueryRowContext(ctx, `SELECT status FROM waste_deliveries WHERE id=$1`, scheduled.Reservation.DeliveryID).Scan(&deliveryStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT status FROM intake_reservations WHERE id=$1`, scheduled.Reservation.ID).Scan(&reservationStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT reserved_grams FROM intake_capacity_windows WHERE id=$1`, window.ID).Scan(&windowReserved); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT reserved_grams FROM intake_contract_daily_capacity WHERE plant_id=$1 AND contract_id=$2 AND service_date=$3`, plantID, contractID, window.ServiceDate).Scan(&dailyReserved); err != nil {
		t.Fatal(err)
	}
	if deliveryStatus != string(Scheduled) || reservationStatus != string(CapacityReserved) || windowReserved != 40000 || dailyReserved != 40000 {
		t.Fatalf("partial cancellation delivery=%s reservation=%s window=%d daily=%d", deliveryStatus, reservationStatus, windowReserved, dailyReserved)
	}
}
