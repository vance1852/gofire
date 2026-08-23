package intake

import (
	"context"
	"database/sql"
	"errors"
	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/audit"
	"github.com/vance1852/gofire/internal/platform"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func intakeIntegrationDB(t *testing.T) *sql.DB {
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
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := platform.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}

type acceptanceFixture struct {
	plantID, userID, contractID, deliveryID int64
	version                                 int64
	requestID                               string
}

func newAcceptanceFixture(t *testing.T, db *sql.DB, status string) acceptanceFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	suffix := time.Now().UTC().Format("20060102150405.000000000")
	var f acceptanceFixture
	f.requestID = "integration-accept-" + strings.ReplaceAll(suffix, ".", "-")
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES($1,$2) RETURNING id`, "INT-"+strings.ReplaceAll(suffix, ".", ""), "Integration Intake").Scan(&f.plantID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'operator','test') RETURNING id`, f.plantID, "intake-"+strings.ReplaceAll(suffix, ".", "")).Scan(&f.userID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_grams) VALUES($1,'Integration Supplier',$2,1000000) RETURNING id`, f.plantID, "permit-"+strings.ReplaceAll(suffix, ".", "")).Scan(&f.contractID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_deliveries(contract_id,external_ref,status,declared_grams) VALUES($1,$2,$3,100000) RETURNING id,version`, f.contractID, "delivery-"+strings.ReplaceAll(suffix, ".", ""), status).Scan(&f.deliveryID, &f.version); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM audit_events WHERE object_type='waste_delivery' AND object_id=$1`, strconv.FormatInt(f.deliveryID, 10))
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM weighings WHERE delivery_id=$1`, f.deliveryID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_deliveries WHERE id=$1`, f.deliveryID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM waste_contracts WHERE id=$1`, f.contractID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM users WHERE id=$1`, f.userID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM plants WHERE id=$1`, f.plantID)
	})
	return f
}

func TestPostgresAcceptCommitsWeighingDeliveryAndAudit(t *testing.T) {
	db := intakeIntegrationDB(t)
	f := newAcceptanceFixture(t, db, string(Arrived))
	when := time.Now().UTC().Truncate(time.Microsecond)
	service := Service{DB: db}
	if err := service.AcceptWithRequestID(context.Background(), f.requestID, f.deliveryID, f.version, 83.25, f.userID, when); err != nil {
		t.Fatal(err)
	}
	var status string
	var version int64
	if err := db.QueryRow(`SELECT status,version FROM waste_deliveries WHERE id=$1`, f.deliveryID).Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if status != string(Accepted) || version != f.version+1 {
		t.Fatalf("delivery status=%s version=%d", status, version)
	}
	var netKG float64
	if err := db.QueryRow(`SELECT net_kg FROM weighings WHERE delivery_id=$1`, f.deliveryID).Scan(&netKG); err != nil {
		t.Fatal(err)
	}
	if netKG != 83.25 {
		t.Fatalf("net kg=%v", netKG)
	}
	var event audit.Record
	var details []byte
	objectID := strconv.FormatInt(f.deliveryID, 10)
	if err := db.QueryRow(`SELECT id,request_id,object_type,object_id,action,result,details FROM audit_events WHERE object_type='waste_delivery' AND object_id=$1`, objectID).Scan(&event.ID, &event.RequestID, &event.ObjectType, &event.ObjectID, &event.Action, &event.Result, &details); err != nil {
		t.Fatal(err)
	}
	if event.RequestID != f.requestID || event.Action != acceptAuditAction || event.Result != "success" || len(details) == 0 {
		t.Fatalf("unexpected audit event %#v details=%s", event, details)
	}
}

func TestPostgresAcceptPersistsFailureAuditWithoutChangingDelivery(t *testing.T) {
	db := intakeIntegrationDB(t)
	f := newAcceptanceFixture(t, db, string(Arrived))
	service := Service{DB: db}
	err := service.AcceptWithRequestID(context.Background(), f.requestID, f.deliveryID, f.version-1, 83.25, f.userID, time.Now().UTC())
	if !errors.Is(err, ErrDeliveryVersion) {
		t.Fatalf("error=%v", err)
	}
	var status string
	var version int64
	if err := db.QueryRow(`SELECT status,version FROM waste_deliveries WHERE id=$1`, f.deliveryID).Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if status != string(Arrived) || version != f.version {
		t.Fatalf("delivery changed status=%s version=%d", status, version)
	}
	var weighings, failures int
	if err := db.QueryRow(`SELECT count(*) FROM weighings WHERE delivery_id=$1`, f.deliveryID).Scan(&weighings); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM audit_events WHERE object_type='waste_delivery' AND object_id=$1 AND result='failure'`, strconv.FormatInt(f.deliveryID, 10)).Scan(&failures); err != nil {
		t.Fatal(err)
	}
	if weighings != 0 || failures != 1 {
		t.Fatalf("weighings=%d failure audits=%d", weighings, failures)
	}
}

func TestPostgresAcceptRejectsOperatorFromAnotherPlant(t *testing.T) {
	db := intakeIntegrationDB(t)
	f := newAcceptanceFixture(t, db, string(Arrived))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	var foreignPlantID, foreignUserID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES($1,'Foreign Intake Plant') RETURNING id`, "INT-FOREIGN-"+suffix).Scan(&foreignPlantID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'operator','test') RETURNING id`, foreignPlantID, "foreign-intake-"+suffix).Scan(&foreignUserID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM users WHERE id=$1`, foreignUserID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM plants WHERE id=$1`, foreignPlantID)
	})

	err := (Service{DB: db}).AcceptWithRequestID(ctx, f.requestID, f.deliveryID, f.version, 83.25, foreignUserID, time.Now().UTC())
	if !errors.Is(err, ErrOperatorNotFound) {
		t.Fatalf("error=%v", err)
	}
	var status string
	var weighings, failures int
	if err := db.QueryRowContext(ctx, `SELECT status FROM waste_deliveries WHERE id=$1`, f.deliveryID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM weighings WHERE delivery_id=$1`, f.deliveryID).Scan(&weighings); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE object_type='waste_delivery' AND object_id=$1 AND result='failure'`, strconv.FormatInt(f.deliveryID, 10)).Scan(&failures); err != nil {
		t.Fatal(err)
	}
	if status != string(Arrived) || weighings != 0 || failures != 1 {
		t.Fatalf("status=%s weighings=%d failure audits=%d", status, weighings, failures)
	}
}

func TestPostgresAcceptRollsBackWhenAuditInsertFails(t *testing.T) {
	db := intakeIntegrationDB(t)
	f := newAcceptanceFixture(t, db, string(Arrived))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, `DROP TRIGGER IF EXISTS gofire_fail_accept_audit_trigger ON audit_events`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DROP FUNCTION IF EXISTS gofire_fail_accept_audit()`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE OR REPLACE FUNCTION gofire_fail_accept_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced audit outage'; END; $$`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = db.ExecContext(cleanupCtx, `DROP TRIGGER IF EXISTS gofire_fail_accept_audit_trigger ON audit_events`)
		_, _ = db.ExecContext(cleanupCtx, `DROP FUNCTION IF EXISTS gofire_fail_accept_audit()`)
	})
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER gofire_fail_accept_audit_trigger BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION gofire_fail_accept_audit()`); err != nil {
		t.Fatal(err)
	}
	service := Service{DB: db}
	err := service.AcceptWithRequestID(ctx, f.requestID, f.deliveryID, f.version, 83.25, f.userID, time.Now().UTC())
	if err == nil || !strings.Contains(err.Error(), "forced audit outage") {
		t.Fatalf("error=%v", err)
	}
	var status string
	var version int64
	if err := db.QueryRowContext(ctx, `SELECT status,version FROM waste_deliveries WHERE id=$1`, f.deliveryID).Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	var weighings, events int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM weighings WHERE delivery_id=$1`, f.deliveryID).Scan(&weighings); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE object_type='waste_delivery' AND object_id=$1`, strconv.FormatInt(f.deliveryID, 10)).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if status != string(Arrived) || version != f.version || weighings != 0 || events != 0 {
		t.Fatalf("partial acceptance status=%s version=%d weighings=%d events=%d", status, version, weighings, events)
	}
}
