package intake

import (
	"context"
	"database/sql"
	"fmt"
	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/platform"
	"os"
	"testing"
	"time"
)

func intakeDB(t *testing.T) *sql.DB {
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := platform.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestDeliveryVersionConflictIsRejected(t *testing.T) {
	db := intakeDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	suffix := time.Now().UnixNano()
	var plantID, contractID, deliveryID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES($1,$2) RETURNING id`, fmt.Sprintf("authoring-%d", suffix), "Authoring plant").Scan(&plantID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_kg) VALUES($1,'supplier',$2,1000) RETURNING id`, plantID, fmt.Sprintf("permit-%d", suffix)).Scan(&contractID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_deliveries(contract_id,external_ref,status,declared_kg) VALUES($1,$2,'scheduled',100) RETURNING id`, contractID, fmt.Sprintf("delivery-%d", suffix)).Scan(&deliveryID); err != nil {
		t.Fatal(err)
	}
	if err := (Service{DB: db}).Arrive(ctx, deliveryID, 99, time.Now()); err == nil {
		t.Fatal("expected optimistic version conflict")
	}
}
