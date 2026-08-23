package maintenance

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

func maintenanceIntegrationDB(t *testing.T) *sql.DB {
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

func TestPostgresMaintenanceAssignmentAndEvents(t *testing.T) {
	db := maintenanceIntegrationDB(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	var plant, id, owner int64
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES($1,'maintenance plant') RETURNING id`, fmt.Sprintf("maintenance-plant-%d", suffix)).Scan(&plant); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'maintenance','hash') RETURNING id`, plant, fmt.Sprintf("maintenance-user-%d", suffix)).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO maintenance_work_orders(plant_id,asset_code,priority,status) VALUES($1,$2,'high','open') RETURNING id`, plant, "FURNACE-1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	r := Repository{DB: db}
	at := time.Date(2026, 8, 23, 1, 0, 0, 0, time.UTC)
	if err := r.AssignWithEvent(ctx, id, 1, owner, at); err != nil {
		t.Fatal(err)
	}
	if err := r.MoveOwned(ctx, id, 2, owner, Assigned, InProgress, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	events, err := r.Events(ctx, id)
	if err != nil || len(events) != 2 {
		t.Fatalf("events=%#v err=%v", events, err)
	}
}
