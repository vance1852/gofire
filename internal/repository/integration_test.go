package repository

import (
	"context"
	"database/sql"
	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/platform"
	"os"
	"testing"
	"time"
)

func repositoryDB(t *testing.T) *sql.DB {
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

func TestPostgresWorkerClaimAndComplete(t *testing.T) {
	db := repositoryDB(t)
	jobs := Jobs{DB: db}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = db.ExecContext(ctx, `DELETE FROM worker_jobs WHERE kind='integration'`)
	if err := jobs.Enqueue(ctx, "integration", 991, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	job, err := jobs.Claim(ctx, time.Now(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if job.Kind != "integration" {
		t.Fatalf("unexpected job %#v", job)
	}
	if err := jobs.CompleteLease(ctx, job, nil, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM worker_jobs WHERE id=$1`, job.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "succeeded" {
		t.Fatalf("status=%s", status)
	}
}
