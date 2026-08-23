package repository

import (
	"context"
	"database/sql"
	"errors"
	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/platform"
	"os"
	"sync"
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

func TestPostgresWorkerLeaseUsesDatabaseClockAndFencing(t *testing.T) {
	db := repositoryDB(t)
	db.SetMaxOpenConns(4)
	jobs := Jobs{DB: db}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	kind := "lease-fencing-" + time.Now().UTC().Format("150405.000000000")
	if err := jobs.Enqueue(ctx, kind, 4401, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM worker_jobs WHERE kind=$1`, kind)
	})

	start := make(chan struct{})
	results := make(chan error, 2)
	claimed := make(chan Job, 1)
	var contenders sync.WaitGroup
	for i := 0; i < 2; i++ {
		contenders.Add(1)
		go func() {
			defer contenders.Done()
			<-start
			job, err := jobs.ClaimKind(ctx, kind, time.Minute)
			if err == nil {
				claimed <- job
			}
			results <- err
		}()
	}
	close(start)
	contenders.Wait()
	close(results)
	successes, empty := 0, 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, sql.ErrNoRows):
			empty++
		default:
			t.Fatalf("claim error=%v", err)
		}
	}
	if successes != 1 || empty != 1 {
		t.Fatalf("successes=%d empty=%d", successes, empty)
	}
	first := <-claimed
	if _, err := db.ExecContext(ctx, `UPDATE worker_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := jobs.CompleteLease(ctx, first, nil, time.Second); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("expired owner completed job: %v", err)
	}
	second, err := jobs.ClaimKind(ctx, kind, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if second.LeaseToken == first.LeaseToken || second.Attempts != first.Attempts+1 {
		t.Fatalf("reclaimed job=%#v first=%#v", second, first)
	}
	if err := jobs.ReleaseLease(ctx, first, "stale cancellation"); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale owner released replacement lease: %v", err)
	}
	if err := jobs.CompleteLease(ctx, second, nil, time.Second); err != nil {
		t.Fatal(err)
	}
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
	job, err := jobs.Claim(ctx, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if job.Kind != "integration" {
		t.Fatalf("unexpected job %#v", job)
	}
	if err := jobs.CompleteLease(ctx, job, nil, time.Second); err != nil {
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
