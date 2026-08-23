package platform

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

func integrationDB(t *testing.T) *sql.DB {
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
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPostgresMigrationsAreRepeatable(t *testing.T) {
	db := integrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN ('plants','worker_jobs','audit_events','idempotency_keys')`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 4 {
		t.Fatalf("expected core tables, got %d", count)
	}
	requiredIndexes := []string{
		"sessions_user_expiry_idx",
		"deliveries_status_idx",
		"batches_status_idx",
		"emission_samples_batch_idx",
		"worker_jobs_claim_idx",
		"audit_object_idx",
	}
	if err := db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM pg_indexes
		WHERE schemaname = current_schema()
		  AND indexname = ANY($1)`, pq.Array(requiredIndexes)).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != len(requiredIndexes) {
		t.Fatalf("required operational indexes=%d, want %d", count, len(requiredIndexes))
	}
}

func TestPostgresConcurrentMigrationStartup(t *testing.T) {
	admin := integrationDB(t)
	schema := "gofire_migration_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = admin.ExecContext(cleanupCtx, `DROP SCHEMA IF EXISTS `+pq.QuoteIdentifier(schema)+` CASCADE`)
	})

	dsn, err := migrationSchemaDSN(os.Getenv("GOFIRE_TEST_DATABASE_URL"), schema)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })

	start := make(chan struct{})
	errorsByReplica := make(chan error, 4)
	var replicas sync.WaitGroup
	for i := 0; i < 4; i++ {
		replicas.Add(1)
		go func() {
			defer replicas.Done()
			<-start
			errorsByReplica <- ApplyMigrations(ctx, db)
		}()
	}
	close(start)
	replicas.Wait()
	close(errorsByReplica)
	for err := range errorsByReplica {
		if err != nil {
			t.Fatalf("concurrent migration failed: %v", err)
		}
	}

	entries, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	expected := 0
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".sql") {
			expected++
		}
	}
	var applied int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != expected {
		t.Fatalf("applied migrations=%d, want %d", applied, expected)
	}
}

func TestPostgresAuthHardeningUpgradesPre006Ledger(t *testing.T) {
	admin := integrationDB(t)
	schema := "gofire_auth_upgrade_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = admin.ExecContext(cleanupCtx, `DROP SCHEMA IF EXISTS `+pq.QuoteIdentifier(schema)+` CASCADE`)
	})

	dsn, err := migrationSchemaDSN(os.Getenv("GOFIRE_TEST_DATABASE_URL"), schema)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations(version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	entries, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".sql") && entry.Name() < "004_burn_recovery.sql" {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		content, err := migrationFiles.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, string(content)); err != nil {
			t.Fatalf("install pre-006 migration %s: %v", name, err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES($1)`, name); err != nil {
			t.Fatal(err)
		}
	}

	var userID int64
	if err := db.QueryRowContext(ctx, `
		WITH plant AS (
			INSERT INTO plants(code, name) VALUES ('AUTH-UPGRADE', 'Authentication Upgrade Plant') RETURNING id
		)
		INSERT INTO users(plant_id, username, role, password_hash)
		SELECT id, 'upgrade-operator', 'operator', 'legacy-hash' FROM plant
		RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	sessionID := uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO sessions(id, user_id, expires_at) VALUES($1, $2, clock_timestamp() + interval '1 hour')`, sessionID, userID); err != nil {
		t.Fatal(err)
	}

	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("upgrade pre-006 schema: %v", err)
	}
	var userVersion, sessionVersion int64
	if err := db.QueryRowContext(ctx, `
		SELECT u.auth_version, s.auth_version
		FROM users u JOIN sessions s ON s.user_id = u.id
		WHERE u.id = $1 AND s.id = $2`, userID, sessionID).Scan(&userVersion, &sessionVersion); err != nil {
		t.Fatal(err)
	}
	if userVersion != 1 || sessionVersion != userVersion {
		t.Fatalf("upgraded auth versions user=%d session=%d", userVersion, sessionVersion)
	}
	var hardened bool
	if err := db.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = '006_auth_hardening.sql')
		   AND to_regclass('auth_login_attempts') IS NOT NULL`).Scan(&hardened); err != nil {
		t.Fatal(err)
	}
	if !hardened {
		t.Fatal("006 authentication hardening migration was not fully applied")
	}
}

func migrationSchemaDSN(dsn, schema string) (string, error) {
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
