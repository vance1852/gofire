package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/auth"
	"github.com/vance1852/gofire/internal/platform"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTransitionEndpointExposesRequestIDAndStateError(t *testing.T) {
	h := Server{}.Handler()
	req := httptest.NewRequest(http.MethodPost, "/v1/batches/transition", strings.NewReader(`{"batch":{"status":"queued"},"next":"completed"}`))
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if res.Header().Get("X-Request-ID") == "" {
		t.Fatal("request id missing")
	}
	if !strings.Contains(res.Body.String(), `"code":"invalid_transition"`) {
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
	plantID, batchID int64
	token            string
}

func testAuthService(db *sql.DB, clock platform.Clock) auth.Service {
	return auth.NewService(auth.Repository{DB: db}, time.Hour, clock)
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
	var userID, contractID, deliveryID int64
	username := fmt.Sprintf("compliance-%d", suffix)
	if err := db.QueryRowContext(ctx, `INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'compliance',$3) RETURNING id`, f.plantID, username, mustPasswordHash(t, "integration-password")).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_contracts(plant_id,supplier,permit_no,max_daily_kg) VALUES($1,'Integration Supplier',$2,10000) RETURNING id`, f.plantID, fmt.Sprintf("permit-%d", suffix)).Scan(&contractID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO waste_deliveries(contract_id,external_ref,status,declared_kg) VALUES($1,$2,'accepted',1000) RETURNING id`, contractID, fmt.Sprintf("delivery-%d", suffix)).Scan(&deliveryID); err != nil {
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

func TestEmissionEndpointPersistsEvaluatedSample(t *testing.T) {
	db := httpIntegrationDB(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	f := seedEmissionFixture(t, db, now)
	h := Server{DB: db, Auth: testAuthService(db, platform.SystemClock{})}.Handler()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/v1/batches/%d/emissions", f.batchID), strings.NewReader(`{"pollutant":"NOx","unit":"mg/Nm3","value":125}`))
	req.Header.Set("Authorization", "Bearer "+f.token)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	var response struct {
		ID      int64  `json:"id"`
		Verdict string `json:"verdict"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.ID < 1 || response.Verdict != "exceeded" {
		t.Fatalf("unexpected response %#v", response)
	}
	var verdict, unit string
	var value float64
	if err := db.QueryRow(`SELECT verdict,unit,value FROM emission_samples WHERE id=$1`, response.ID).Scan(&verdict, &unit, &value); err != nil {
		t.Fatal(err)
	}
	if verdict != "exceeded" || unit != "mg/Nm3" || value != 125 {
		t.Fatalf("unexpected persisted sample verdict=%s unit=%s value=%v", verdict, unit, value)
	}
}

func TestEmissionEndpointMapsUnitValidationError(t *testing.T) {
	db := httpIntegrationDB(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	f := seedEmissionFixture(t, db, now)
	h := Server{DB: db, Auth: testAuthService(db, platform.SystemClock{})}.Handler()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/v1/batches/%d/emissions", f.batchID), strings.NewReader(`{"pollutant":"NOx","unit":"ppm","value":125}`))
	req.Header.Set("Authorization", "Bearer "+f.token)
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
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), `"code":"unauthorized"`) || !strings.Contains(res.Body.String(), `"request_id":`) {
		t.Fatalf("unexpected body %s", res.Body.String())
	}
}
