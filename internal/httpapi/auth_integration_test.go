package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vance1852/gofire/internal/auth"
	"github.com/vance1852/gofire/internal/platform"
)

const authIntegrationPassword = "correct-horse-battery"

var authIntegrationNow = time.Date(2030, time.April, 12, 8, 30, 0, 0, time.UTC)

type authHTTPFixture struct {
	plantID        int64
	batchID        int64
	complianceUser string
	operatorUser   string
	inactiveUser   string
}

func seedAuthHTTPFixture(t *testing.T, db *sql.DB) authHTTPFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	suffix := uuid.NewString()
	fixture := authHTTPFixture{
		complianceUser: "compliance-http-" + suffix,
		operatorUser:   "operator-http-" + suffix,
		inactiveUser:   "inactive-http-" + suffix,
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO plants(code, name)
		VALUES ($1, 'Authentication HTTP Plant')
		RETURNING id`, "auth-http-"+suffix).Scan(&fixture.plantID); err != nil {
		t.Fatal(err)
	}
	passwordHash := mustPasswordHash(t, authIntegrationPassword)
	for _, user := range []struct {
		username string
		role     auth.Role
		active   bool
	}{
		{fixture.complianceUser, auth.RoleCompliance, true},
		{fixture.operatorUser, auth.RoleOperator, true},
		{fixture.inactiveUser, auth.RoleOperator, false},
	} {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO users(plant_id, username, role, password_hash, active)
			VALUES ($1, $2, $3, $4, $5)`, fixture.plantID, user.username, user.role, passwordHash, user.active); err != nil {
			t.Fatal(err)
		}
	}
	var contractID, deliveryID int64
	if err := db.QueryRowContext(ctx, `
		INSERT INTO waste_contracts(plant_id, supplier, permit_no, max_daily_kg)
		VALUES ($1, 'Authentication Supplier', $2, 10000)
		RETURNING id`, fixture.plantID, "auth-permit-"+suffix).Scan(&contractID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO waste_deliveries(contract_id, external_ref, status, declared_kg)
		VALUES ($1, $2, 'accepted', 1000)
		RETURNING id`, contractID, "auth-delivery-"+suffix).Scan(&deliveryID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO incineration_batches(plant_id, delivery_id, furnace_no, status)
		VALUES ($1, $2, 'AUTH-FURNACE', 'burning')
		RETURNING id`, fixture.plantID, deliveryID).Scan(&fixture.batchID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO emission_limits(plant_id, pollutant, limit_value, unit, valid_from)
		VALUES ($1, 'NOx', 100, 'mg/Nm3', '2020-01-01T00:00:00Z')`, fixture.plantID); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func authHTTPServer(db *sql.DB, now time.Time) http.Handler {
	clock := platform.FixedClock{Value: now}
	service := auth.NewService(auth.Repository{DB: db}, time.Hour, clock)
	return Server{DB: db, Auth: service}.Handler()
}

func authRequest(t *testing.T, handler http.Handler, method, path, body, token, requestID string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("X-Request-ID", requestID)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func loginThroughHTTP(t *testing.T, handler http.Handler, username, requestID string) loginResponse {
	t.Helper()
	body := fmt.Sprintf(`{"username":%q,"password":%q}`, username, authIntegrationPassword)
	response := authRequest(t, handler, http.MethodPost, "/v1/auth/login", body, "", requestID)
	if response.Code != http.StatusCreated {
		t.Fatalf("login status=%d body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("X-Request-ID") != requestID || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("login headers request_id=%q cache_control=%q", response.Header().Get("X-Request-ID"), response.Header().Get("Cache-Control"))
	}
	if strings.Contains(response.Body.String(), authIntegrationPassword) || strings.Contains(response.Body.String(), "password") || strings.Contains(response.Body.String(), "$2") {
		t.Fatalf("login response leaked password material: %s", response.Body.String())
	}
	var output loginResponse
	if err := json.Unmarshal(response.Body.Bytes(), &output); err != nil {
		t.Fatal(err)
	}
	if output.AccessToken == "" || output.TokenType != "Bearer" || !output.ExpiresAt.Equal(authIntegrationNow.Add(time.Hour)) {
		t.Fatalf("unexpected login response %#v", output)
	}
	return output
}

func assertAPIError(t *testing.T, response *httptest.ResponseRecorder, status int, code, requestID string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var envelope platform.ErrorResponse
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Code != code || envelope.RequestID != requestID || envelope.Message == "" {
		t.Fatalf("unexpected error envelope %#v", envelope)
	}
}

func TestPostgresAuthenticationHTTPLifecycleAndRoleBoundary(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	handler := authHTTPServer(db, authIntegrationNow)

	complianceLogin := loginThroughHTTP(t, handler, fixture.complianceUser, "auth-login-compliance")
	session := authRequest(t, handler, http.MethodGet, "/v1/auth/session", "", complianceLogin.AccessToken, "auth-session")
	if session.Code != http.StatusOK || !strings.Contains(session.Body.String(), `"role":"compliance"`) {
		t.Fatalf("session status=%d body=%s", session.Code, session.Body.String())
	}
	if strings.Contains(session.Body.String(), "password") || session.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("session response leaked or was cacheable: %s", session.Body.String())
	}

	emissionPath := fmt.Sprintf("/v1/batches/%d/emissions", fixture.batchID)
	complianceEmission := authRequest(t, handler, http.MethodPost, emissionPath, `{"pollutant":"NOx","unit":"mg/Nm3","value":90}`, complianceLogin.AccessToken, "auth-emission-compliance")
	if complianceEmission.Code != http.StatusCreated {
		t.Fatalf("compliance emission status=%d body=%s", complianceEmission.Code, complianceEmission.Body.String())
	}

	operatorLogin := loginThroughHTTP(t, handler, fixture.operatorUser, "auth-login-operator")
	operatorEmission := authRequest(t, handler, http.MethodPost, emissionPath, `{"pollutant":"NOx","unit":"mg/Nm3","value":95}`, operatorLogin.AccessToken, "auth-emission-operator")
	assertAPIError(t, operatorEmission, http.StatusForbidden, "forbidden", "auth-emission-operator")

	logout := authRequest(t, handler, http.MethodPost, "/v1/auth/logout", "", complianceLogin.AccessToken, "auth-logout")
	if logout.Code != http.StatusNoContent || logout.Body.Len() != 0 || logout.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("logout status=%d body=%s", logout.Code, logout.Body.String())
	}
	revoked := authRequest(t, handler, http.MethodGet, "/v1/auth/session", "", complianceLogin.AccessToken, "auth-after-logout")
	assertAPIError(t, revoked, http.StatusUnauthorized, "session_revoked", "auth-after-logout")

	invalidLogout := authRequest(t, handler, http.MethodPost, "/v1/auth/logout", "", uuid.NewString(), "auth-invalid-logout")
	assertAPIError(t, invalidLogout, http.StatusUnauthorized, "unauthorized", "auth-invalid-logout")
}

func TestPostgresAuthenticationHTTPClassifiesExpiryAndInactiveAccounts(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	handler := authHTTPServer(db, authIntegrationNow)

	operatorLogin := loginThroughHTTP(t, handler, fixture.operatorUser, "auth-expiry-login")
	expiredHandler := authHTTPServer(db, authIntegrationNow.Add(time.Hour))
	expired := authRequest(t, expiredHandler, http.MethodGet, "/v1/auth/session", "", operatorLogin.AccessToken, "auth-expired")
	assertAPIError(t, expired, http.StatusUnauthorized, "session_expired", "auth-expired")

	inactiveLoginBody := fmt.Sprintf(`{"username":%q,"password":%q}`, fixture.inactiveUser, authIntegrationPassword)
	inactiveLogin := authRequest(t, handler, http.MethodPost, "/v1/auth/login", inactiveLoginBody, "", "auth-inactive-login")
	assertAPIError(t, inactiveLogin, http.StatusForbidden, "account_inactive", "auth-inactive-login")

	wrongPasswordBody := fmt.Sprintf(`{"username":%q,"password":"deliberately-wrong-password"}`, fixture.operatorUser)
	wrongPassword := authRequest(t, handler, http.MethodPost, "/v1/auth/login", wrongPasswordBody, "", "auth-wrong-password")
	assertAPIError(t, wrongPassword, http.StatusUnauthorized, "invalid_credentials", "auth-wrong-password")
	if strings.Contains(wrongPassword.Body.String(), "deliberately-wrong-password") || strings.Contains(wrongPassword.Body.String(), "$2") {
		t.Fatalf("credential failure leaked password material: %s", wrongPassword.Body.String())
	}

	activeLogin := loginThroughHTTP(t, handler, fixture.complianceUser, "auth-deactivate-login")
	if _, err := db.Exec(`UPDATE users SET active = false WHERE username = $1`, fixture.complianceUser); err != nil {
		t.Fatal(err)
	}
	deactivated := authRequest(t, handler, http.MethodGet, "/v1/auth/session", "", activeLogin.AccessToken, "auth-deactivated")
	assertAPIError(t, deactivated, http.StatusForbidden, "account_inactive", "auth-deactivated")
}

func TestPostgresAuthenticationHTTPStoresOnlyBcryptPasswordHashes(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	var hash string
	if err := db.QueryRow(`SELECT password_hash FROM users WHERE username = $1`, fixture.complianceUser).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if hash == authIntegrationPassword || !strings.HasPrefix(hash, "$2") {
		t.Fatalf("password was not stored as bcrypt: %q", hash)
	}
}

func TestPostgresAuthenticationHTTPPropagatesCanceledRequestContext(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	handler := authHTTPServer(db, authIntegrationNow)
	body := fmt.Sprintf(`{"username":%q,"password":%q}`, fixture.complianceUser, authIntegrationPassword)
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Request-ID", "auth-canceled-context")
	ctx, cancel := context.WithCancel(request.Context())
	cancel()
	request = request.WithContext(ctx)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	assertAPIError(t, response, http.StatusServiceUnavailable, "auth_unavailable", "auth-canceled-context")

	var sessions int
	if err := db.QueryRow(`
		SELECT count(*)
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE u.username = $1`, fixture.complianceUser).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if sessions != 0 {
		t.Fatalf("canceled login persisted %d sessions", sessions)
	}
}
