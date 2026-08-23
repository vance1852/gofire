package worker

import (
	"context"
	"database/sql"
	"errors"
	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/platform"
	"github.com/vance1852/gofire/internal/repository"
	"log/slog"
	"os"
	"testing"
	"time"
)

func workerAuthoringDB(t *testing.T) *sql.DB {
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

func TestWorkerCancellationReleasesLease(t *testing.T) {
	db := workerAuthoringDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	kind := "authoring-cancel-lease"
	jobs := repository.Jobs{DB: db}
	_, _ = db.ExecContext(context.Background(), `DELETE FROM worker_jobs WHERE kind=$1`, kind)
	if err := jobs.Enqueue(context.Background(), kind, time.Now().UnixNano(), time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	w := Worker{
		Jobs: jobs, Interval: time.Millisecond, Lease: time.Minute,
		Logger: slog.Default(),
		Handler: func(context.Context, repository.Job) error {
			cancel()
			return errors.New("handler interrupted")
		},
	}
	if err := w.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("run error=%v", err)
	}
	var status string
	if err := db.QueryRowContext(context.Background(), `SELECT status FROM worker_jobs WHERE kind=$1`, kind).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "retryable" {
		t.Fatalf("cancelled worker left job %s", status)
	}
}
