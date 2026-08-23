package burn

import (
	"context"
	"database/sql"
	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/platform"
	"os"
	"testing"
	"time"
)

func TestTransitionRollsBackWithoutEvent(t *testing.T) {
	dsn := os.Getenv("GOFIRE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("GOFIRE_TEST_DATABASE_URL is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := platform.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	_, _ = db.ExecContext(ctx, `TRUNCATE burn_events, incineration_batches, waste_deliveries, waste_contracts, plants CASCADE`)
	var plantID, contractID, deliveryID, batchID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES('TEST-BURN','Test') RETURNING id`).Scan(&plantID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_kg) VALUES($1,'supplier','permit',100) RETURNING id`, plantID).Scan(&contractID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_deliveries(contract_id,external_ref,status,declared_kg) VALUES($1,'private-1','accepted',10) RETURNING id`, contractID).Scan(&deliveryID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO incineration_batches(plant_id,delivery_id,furnace_no,status) VALUES($1,$2,'F1','queued') RETURNING id`, plantID, deliveryID).Scan(&batchID); err != nil {
		t.Fatal(err)
	}
	repo := Repository{DB: db}
	err = repo.Transition(ctx, batchID, 1, Feeding, time.Now(), Event{Type: "feeding", Payload: []byte(`{}`), At: time.Now()})
	if err == nil {
		t.Fatal("expected event failure")
	}
	var status string
	var version int64
	if err := db.QueryRowContext(ctx, `SELECT status,version FROM incineration_batches WHERE id=$1`, batchID).Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if status != "queued" || version != 1 {
		t.Fatalf("state committed without event: status=%s version=%d", status, version)
	}
}
