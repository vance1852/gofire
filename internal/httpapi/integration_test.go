package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/lib/pq"
	"github.com/vance1852/gofire/internal/auth"
	"github.com/vance1852/gofire/internal/platform"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTransitionEndpointRequiresAuthentication(t *testing.T) {
	h := Server{}.Handler()
	req := httptest.NewRequest(http.MethodPost, "/v1/batches/1/transition", strings.NewReader(`{"version":1,"next":"feeding"}`))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if res.Header().Get("X-Request-ID") == "" {
		t.Fatal("request id missing")
	}
	if !strings.Contains(res.Body.String(), `"code":"unauthorized"`) {
		t.Fatalf("unexpected body %s", res.Body.String())
	}
}

func httpIntegrationDB(t *testing.T) *sql.DB {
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
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := platform.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}

type emissionFixture struct {
	plantID, batchID, userID int64
	token                    string
}

func testAuthService(db *sql.DB, clock platform.Clock) auth.Service {
	return auth.NewService(auth.Repository{DB: db}, time.Hour)
}

func mustPasswordHash(t *testing.T, password string) string {
	t.Helper()
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func seedEmissionFixture(t *testing.T, db *sql.DB, now time.Time) emissionFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	suffix := time.Now().UnixNano()
	var f emissionFixture
	if err := db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES($1,$2) RETURNING id`, fmt.Sprintf("http-emission-%d", suffix), "HTTP Emission Plant").Scan(&f.plantID); err != nil {
		t.Fatal(err)
	}
	var contractID, deliveryID int64
	username := fmt.Sprintf("compliance-%d", suffix)
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'compliance',$3) RETURNING id`, f.plantID, username, mustPasswordHash(t, "integration-password")).Scan(&f.userID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_grams) VALUES($1,'Integration Supplier',$2,10000000) RETURNING id`, f.plantID, fmt.Sprintf("permit-%d", suffix)).Scan(&contractID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_deliveries(contract_id,external_ref,status,declared_grams) VALUES($1,$2,'accepted',1000000) RETURNING id`, contractID, fmt.Sprintf("delivery-%d", suffix)).Scan(&deliveryID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO incineration_batches(plant_id,delivery_id,furnace_no,status) VALUES($1,$2,'F-HTTP','burning') RETURNING id`, f.plantID, deliveryID).Scan(&f.batchID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO emission_limits(plant_id,pollutant,limit_value,unit,valid_from) VALUES($1,'NOx',100,'mg/Nm3',$2)`, f.plantID, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	result, err := testAuthService(db, platform.SystemClock{}).Login(ctx, username, "integration-password")
	if err != nil {
		t.Fatal(err)
	}
	f.token = result.Token
	return f
}

func installEmissionAuditFailure(t *testing.T, db *sql.DB, requestID string) {
	t.Helper()
	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	functionName := pq.QuoteIdentifier("gofire_fail_emission_audit_" + suffix)
	triggerName := pq.QuoteIdentifier("gofire_fail_emission_audit_trigger_" + suffix)
	statement := fmt.Sprintf(`
		CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION USING ERRCODE = 'P0001', MESSAGE = 'forced emission audit failure';
			RETURN NEW;
		END
		$$;
		CREATE TRIGGER %s BEFORE INSERT ON audit_events
		FOR EACH ROW WHEN (NEW.request_id = %s)
		EXECUTE FUNCTION %s()`, functionName, triggerName, pq.QuoteLiteral(requestID), functionName)
	if _, err := db.Exec(statement); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(fmt.Sprintf(`DROP TRIGGER IF EXISTS %s ON audit_events; DROP FUNCTION IF EXISTS %s()`, triggerName, functionName))
	})
}

func TestEmissionEndpointPersistsEvaluatedSample(t *testing.T) {
	db := httpIntegrationDB(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	f := seedEmissionFixture(t, db, now)
	h := Server{DB: db, Auth: testAuthService(db, platform.SystemClock{})}.Handler()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/v1/batches/%d/emissions", f.batchID), strings.NewReader(`{"pollutant":"NOx","unit":"mg/Nm3","value":125}`))
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "emission-exceeded")
	req.Header.Set("Idempotency-Key", "emission-exceeded-key")
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	var response recordEmissionResponse
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.ID < 1 || response.LimitID < 1 || response.AlertID < 1 || response.Verdict != "exceeded" || response.LimitValue != 100 || response.Replayed {
		t.Fatalf("unexpected response %#v", response)
	}
	var verdict, unit, alertStatus string
	var value float64
	var auditCount int
	if err := db.QueryRow(`
		SELECT s.verdict, s.unit, s.value, a.status,
		       (SELECT count(*) FROM audit_events e WHERE e.request_id = 'emission-exceeded' AND e.object_type = 'emission_sample' AND e.object_id = s.id::text)
		FROM emission_samples s
		JOIN emission_alerts a ON a.sample_id = s.id
		WHERE s.id = $1`, response.ID).Scan(&verdict, &unit, &value, &alertStatus, &auditCount); err != nil {
		t.Fatal(err)
	}
	if verdict != "exceeded" || unit != "mg/Nm3" || value != 125 || alertStatus != "open" || auditCount != 1 {
		t.Fatalf("unexpected persisted workflow verdict=%s unit=%s value=%v alert=%s audit=%d", verdict, unit, value, alertStatus, auditCount)
	}
}

func TestEmissionEndpointReplaysIdenticalRequestAndRejectsPayloadDrift(t *testing.T) {
	db := httpIntegrationDB(t)
	f := seedEmissionFixture(t, db, time.Now().UTC().Truncate(time.Microsecond))
	h := Server{DB: db, Auth: testAuthService(db, platform.SystemClock{})}.Handler()
	path := fmt.Sprintf("/v1/batches/%d/emissions", f.batchID)
	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	requestKey := "emission-idempotent-" + suffix
	createRequestID := "emission-create-" + suffix
	request := func(value, requestID string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"pollutant":"NOx","unit":"mg/Nm3","value":`+value+`}`))
		req.Header.Set("Authorization", "Bearer "+f.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Request-ID", requestID)
		req.Header.Set("Idempotency-Key", requestKey)
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)
		return response
	}

	created := request("90", createRequestID)
	if created.Code != http.StatusCreated {
		t.Fatalf("created status=%d body=%s", created.Code, created.Body.String())
	}
	var first recordEmissionResponse
	if err := json.Unmarshal(created.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE incineration_batches SET status='completed' WHERE id=$1`, f.batchID); err != nil {
		t.Fatal(err)
	}
	replayed := request("90", "emission-replay-"+suffix)
	if replayed.Code != http.StatusOK {
		t.Fatalf("replayed status=%d body=%s", replayed.Code, replayed.Body.String())
	}
	var second recordEmissionResponse
	if err := json.Unmarshal(replayed.Body.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	if !second.Replayed || second.ID != first.ID || second.LimitID != first.LimitID || !second.SampledAt.Equal(first.SampledAt) {
		t.Fatalf("first=%#v replay=%#v", first, second)
	}
	conflict := request("91", "emission-conflict-"+suffix)
	if conflict.Code != http.StatusConflict || !strings.Contains(conflict.Body.String(), `"code":"request_conflict"`) {
		t.Fatalf("conflict status=%d body=%s", conflict.Code, conflict.Body.String())
	}
	var samples, audits int
	if err := db.QueryRow(`SELECT count(*) FROM emission_samples WHERE batch_id=$1`, f.batchID).Scan(&samples); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM audit_events WHERE request_id=$1 AND object_type='emission_sample' AND object_id=$2`, createRequestID, strconv.FormatInt(first.ID, 10)).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if samples != 1 || audits != 1 {
		t.Fatalf("idempotent workflow samples=%d audits=%d", samples, audits)
	}
}

func TestEmissionEndpointRejectsCrossPlantBatchWithoutWriting(t *testing.T) {
	db := httpIntegrationDB(t)
	owner := seedEmissionFixture(t, db, time.Now().UTC().Truncate(time.Microsecond))
	intruder := seedEmissionFixture(t, db, time.Now().UTC().Truncate(time.Microsecond))
	h := Server{DB: db, Auth: testAuthService(db, platform.SystemClock{})}.Handler()
	requestKey := fmt.Sprintf("cross-plant-emission-%d", time.Now().UnixNano())
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/v1/batches/%d/emissions", owner.batchID), strings.NewReader(`{"pollutant":"NOx","unit":"mg/Nm3","value":90}`))
	req.Header.Set("Authorization", "Bearer "+intruder.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", requestKey)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusNotFound || !strings.Contains(res.Body.String(), `"code":"batch_not_found"`) {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM emission_samples WHERE batch_id=$1 OR request_key=$2`, owner.batchID, requestKey).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("cross-plant request persisted %d samples", count)
	}
}

func TestEmissionEndpointRollsBackSampleAndAlertWhenAuditFails(t *testing.T) {
	db := httpIntegrationDB(t)
	f := seedEmissionFixture(t, db, time.Now().UTC().Truncate(time.Microsecond))
	requestID := fmt.Sprintf("emission-audit-failure-%d", time.Now().UnixNano())
	requestKey := requestID + "-key"
	installEmissionAuditFailure(t, db, requestID)
	h := Server{DB: db, Auth: testAuthService(db, platform.SystemClock{})}.Handler()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/v1/batches/%d/emissions", f.batchID), strings.NewReader(`{"pollutant":"NOx","unit":"mg/Nm3","value":125}`))
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", requestID)
	req.Header.Set("Idempotency-Key", requestKey)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusServiceUnavailable || !strings.Contains(res.Body.String(), `"code":"store_unavailable"`) {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	var samples, alerts, audits int
	if err := db.QueryRow(`SELECT count(*) FROM emission_samples WHERE batch_id=$1 AND request_key=$2`, f.batchID, requestKey).Scan(&samples); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM emission_alerts WHERE batch_id=$1`, f.batchID).Scan(&alerts); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM audit_events WHERE request_id=$1`, requestID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if samples != 0 || alerts != 0 || audits != 0 {
		t.Fatalf("failed transaction leaked samples=%d alerts=%d audits=%d", samples, alerts, audits)
	}
}

func TestEmissionEndpointCancellationInterruptsActorLockWait(t *testing.T) {
	db := httpIntegrationDB(t)
	f := seedEmissionFixture(t, db, time.Now().UTC().Truncate(time.Microsecond))
	lockTx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lockTx.Rollback()
	var lockedID int64
	if err := lockTx.QueryRow(`SELECT id FROM users WHERE id=$1 FOR UPDATE`, f.userID).Scan(&lockedID); err != nil {
		t.Fatal(err)
	}

	requestKey := fmt.Sprintf("canceled-emission-%d", time.Now().UnixNano())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/v1/batches/%d/emissions", f.batchID), strings.NewReader(`{"pollutant":"NOx","unit":"mg/Nm3","value":90}`)).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", requestKey)
	response := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		Server{DB: db, Auth: testAuthService(db, platform.SystemClock{})}.Handler().ServeHTTP(response, req)
		close(done)
	}()

	waitDeadline := time.Now().Add(5 * time.Second)
	for {
		var waiting bool
		if err := db.QueryRow(`
			SELECT EXISTS(
				SELECT 1 FROM pg_stat_activity
				WHERE datname = current_database()
				  AND wait_event_type = 'Lock'
				  AND query LIKE '%%gofire_emission_actor_lock%%'
			)`).Scan(&waiting); err != nil {
			cancel()
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(waitDeadline) {
			cancel()
			t.Fatal("emission request did not reach the actor row lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("canceled emission request did not return")
	}
	if response.Code != http.StatusRequestTimeout || !strings.Contains(response.Body.String(), `"code":"request_canceled"`) {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM emission_samples WHERE request_key=$1`, requestKey).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("canceled request persisted %d samples", count)
	}
}

func TestEmissionEndpointMapsUnitValidationError(t *testing.T) {
	db := httpIntegrationDB(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	f := seedEmissionFixture(t, db, now)
	h := Server{DB: db, Auth: testAuthService(db, platform.SystemClock{})}.Handler()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/v1/batches/%d/emissions", f.batchID), strings.NewReader(`{"pollutant":"NOx","unit":"ppm","value":125}`))
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "invalid-unit-sample")
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), `"code":"invalid_unit"`) || !strings.Contains(res.Body.String(), `"request_id":`) {
		t.Fatalf("unexpected body %s", res.Body.String())
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM emission_samples WHERE batch_id=$1`, f.batchID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("invalid sample was persisted: count=%d", count)
	}
}

func TestEmissionEndpointRequiresComplianceRole(t *testing.T) {
	db := httpIntegrationDB(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	f := seedEmissionFixture(t, db, now)
	ctx := context.Background()
	var userID int64
	username := fmt.Sprintf("operator-%d", time.Now().UnixNano())
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'operator',$3) RETURNING id`, f.plantID, username, mustPasswordHash(t, "integration-password")).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	result, err := testAuthService(db, platform.SystemClock{}).Login(ctx, username, "integration-password")
	if err != nil {
		t.Fatal(err)
	}
	h := Server{DB: db, Auth: testAuthService(db, platform.SystemClock{})}.Handler()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/v1/batches/%d/emissions", f.batchID), strings.NewReader(`{"pollutant":"NOx","unit":"mg/Nm3","value":90}`))
	req.Header.Set("Authorization", "Bearer "+result.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "operator-sample")
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), `"code":"forbidden"`) || !strings.Contains(res.Body.String(), `"request_id":`) {
		t.Fatalf("unexpected body %s", res.Body.String())
	}
}

func TestEmissionEndpointRequiresAuthentication(t *testing.T) {
	h := Server{}.Handler()
	req := httptest.NewRequest(http.MethodPost, "/v1/batches/1/emissions", strings.NewReader(`{"pollutant":"NOx","unit":"mg/Nm3","value":90}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "unauthenticated-sample")
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), `"code":"unauthorized"`) || !strings.Contains(res.Body.String(), `"request_id":`) {
		t.Fatalf("unexpected body %s", res.Body.String())
	}
}
