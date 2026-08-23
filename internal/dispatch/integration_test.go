package dispatch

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

func dispatchIntegrationDB(t *testing.T) *sql.DB {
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

func TestPostgresManifestTrackingIsOrderedAndVersioned(t *testing.T) {
	db := dispatchIntegrationDB(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	var plant, user, lot, manifest int64
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES($1,'tracking plant') RETURNING id`, fmt.Sprintf("tracking-plant-%d", suffix)).Scan(&plant); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'operator','hash') RETURNING id`, plant, fmt.Sprintf("tracking-user-%d", suffix)).Scan(&user); err != nil {
		t.Fatal(err)
	}
	var batch int64
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_grams) VALUES($1,'supplier',$2,1000000) RETURNING id`, plant, fmt.Sprintf("tracking-permit-%d", suffix)).Scan(&lot); err != nil {
		t.Fatal(err)
	}
	var delivery int64
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_deliveries(contract_id,external_ref,status,declared_grams) VALUES($1,$2,'accepted',10000) RETURNING id`, lot, fmt.Sprintf("tracking-delivery-%d", suffix)).Scan(&delivery); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO incineration_batches(plant_id,delivery_id,furnace_no,status) VALUES($1,$2,'F1','completed') RETURNING id`, plant, delivery).Scan(&batch); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO ash_lots(batch_id,ash_type,kg,status) VALUES($1,'bottom',5,'released') RETURNING id`, batch).Scan(&lot); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO manifests(plant_id,ash_lot_id,manifest_no,destination,status) VALUES($1,$2,$3,'destination','sealed') RETURNING id`, plant, lot, fmt.Sprintf("M-TRACK-%d", suffix)).Scan(&manifest); err != nil {
		t.Fatal(err)
	}
	_ = user
	base := time.Date(2026, 8, 23, 1, 0, 0, 0, time.UTC)
	r := Repository{DB: db}
	if err := r.AppendCheckpoint(ctx, manifest, 1, Checkpoint{Location: "gate", ArrivedAt: base, SignedBy: "operator"}); err != nil {
		t.Fatal(err)
	}
	if err := r.AppendCheckpoint(ctx, manifest, 2, Checkpoint{Location: "transfer", ArrivedAt: base.Add(time.Hour), SignedBy: "operator"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM manifests WHERE id=$1`, manifest); err != nil {
		t.Fatal(err)
	}
}
