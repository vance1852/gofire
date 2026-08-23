package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vance1852/gofire/internal/auth"
	"github.com/vance1852/gofire/internal/platform"
)

const authIntegrationPassword = "correct-horse-battery"

type authHTTPFixture struct {
	plantID         int64
	batchID         int64
	complianceID    int64
	operatorID      int64
	legacyShortID   int64
	legacyLongID    int64
	complianceUser  string
	operatorUser    string
	inactiveUser    string
	legacyShortUser string
	legacyLongUser  string
}

func seedAuthHTTPFixture(t *testing.T, db *sql.DB) authHTTPFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	suffix := uuid.NewString()
	fixture := authHTTPFixture{
		complianceUser:  "compliance-http-" + suffix,
		operatorUser:    "operator-http-" + suffix,
		inactiveUser:    "inactive-http-" + suffix,
		legacyShortUser: "legacy-short-http-" + suffix,
		legacyLongUser:  "legacy-long-http-" + suffix,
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
		var userID int64
		if err := db.QueryRowContext(ctx, `
			INSERT INTO users(plant_id, username, role, password_hash, active)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id`, fixture.plantID, user.username, user.role, passwordHash, user.active).Scan(&userID); err != nil {
			t.Fatal(err)
		}
		switch user.username {
		case fixture.complianceUser:
			fixture.complianceID = userID
		case fixture.operatorUser:
			fixture.operatorID = userID
		}
	}
	for _, legacy := range []struct {
		username string
		password string
	}{
		{fixture.legacyShortUser, "short"},
		{fixture.legacyLongUser, strings.Repeat("historical-secret", 8)},
	} {
		legacyDigest := sha256.Sum256([]byte(legacy.password))
		var userID int64
		if err := db.QueryRowContext(ctx, `
			INSERT INTO users(plant_id, username, role, password_hash, active)
			VALUES ($1, $2, 'operator', $3, true)
			RETURNING id`, fixture.plantID, legacy.username, hex.EncodeToString(legacyDigest[:])).Scan(&userID); err != nil {
			t.Fatal(err)
		}
		if legacy.username == fixture.legacyShortUser {
			fixture.legacyShortID = userID
		} else {
			fixture.legacyLongID = userID
		}
	}
	var contractID, deliveryID int64
	if err := db.QueryRowContext(ctx, `
		INSERT INTO waste_contracts(plant_id, supplier, permit_no, max_daily_grams)
		VALUES ($1, 'Authentication Supplier', $2, 10000000)
		RETURNING id`, fixture.plantID, "auth-permit-"+suffix).Scan(&contractID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO waste_deliveries(contract_id, external_ref, status, declared_grams)
		VALUES ($1, $2, 'accepted', 1000000)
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

func authHTTPServer(db *sql.DB) http.Handler {
	service := auth.NewService(auth.Repository{DB: db}, time.Hour)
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
	if strings.Contains(path, "/emissions") && requestID != "" {
		request.Header.Set("Idempotency-Key", requestID+"-key")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func loginThroughHTTP(t *testing.T, handler http.Handler, username, requestID string) loginResponse {
	return loginWithPasswordThroughHTTP(t, handler, username, authIntegrationPassword, requestID)
}

func loginWithPasswordThroughHTTP(t *testing.T, handler http.Handler, username, password, requestID string) loginResponse {
	t.Helper()
	startedAt := time.Now().UTC()
	body := fmt.Sprintf(`{"username":%q,"password":%q}`, username, password)
	response := authRequest(t, handler, http.MethodPost, "/v1/auth/login", body, "", requestID)
	if response.Code != http.StatusCreated {
		t.Fatalf("login status=%d body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("X-Request-ID") != requestID || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("login headers request_id=%q cache_control=%q", response.Header().Get("X-Request-ID"), response.Header().Get("Cache-Control"))
	}
	if strings.Contains(response.Body.String(), strconv.Quote(password)) || strings.Contains(response.Body.String(), "password") || strings.Contains(response.Body.String(), "$2") {
		t.Fatalf("login response leaked password material: %s", response.Body.String())
	}
	var output loginResponse
	if err := json.Unmarshal(response.Body.Bytes(), &output); err != nil {
		t.Fatal(err)
	}
	if output.AccessToken == "" || output.TokenType != "Bearer" || output.ExpiresAt.Before(startedAt.Add(59*time.Minute)) || output.ExpiresAt.After(time.Now().UTC().Add(61*time.Minute)) {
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
	handler := authHTTPServer(db)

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
	handler := authHTTPServer(db)

	operatorLogin := loginThroughHTTP(t, handler, fixture.operatorUser, "auth-expiry-login")
	if _, err := db.Exec(`UPDATE sessions SET expires_at = clock_timestamp() WHERE id = $1`, operatorLogin.AccessToken); err != nil {
		t.Fatal(err)
	}
	expired := authRequest(t, handler, http.MethodGet, "/v1/auth/session", "", operatorLogin.AccessToken, "auth-expired")
	assertAPIError(t, expired, http.StatusUnauthorized, "session_expired", "auth-expired")

	inactiveLoginBody := fmt.Sprintf(`{"username":%q,"password":%q}`, fixture.inactiveUser, authIntegrationPassword)
	inactiveLogin := authRequest(t, handler, http.MethodPost, "/v1/auth/login", inactiveLoginBody, "", "auth-inactive-login")
	assertAPIError(t, inactiveLogin, http.StatusUnauthorized, "invalid_credentials", "auth-inactive-login")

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

func TestPostgresAuthenticationHTTPUpgradesHistoricalPasswordLengths(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	handler := authHTTPServer(db)
	for _, test := range []struct {
		name       string
		username   string
		password   string
		wantPrefix string
	}{
		{name: "short", username: fixture.legacyShortUser, password: "short", wantPrefix: "$2"},
		{name: "beyond bcrypt limit", username: fixture.legacyLongUser, password: strings.Repeat("historical-secret", 8), wantPrefix: "$gofire$bcrypt-sha256$"},
	} {
		t.Run(test.name, func(t *testing.T) {
			loginWithPasswordThroughHTTP(t, handler, test.username, test.password, "auth-legacy-"+strings.ReplaceAll(test.name, " ", "-"))
			var hash string
			if err := db.QueryRow(`SELECT password_hash FROM users WHERE username = $1`, test.username).Scan(&hash); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(hash, test.wantPrefix) {
				t.Fatalf("migrated hash prefix=%q hash=%q", test.wantPrefix, hash)
			}
			if err := auth.VerifyPassword(hash, test.password); err != nil {
				t.Fatalf("migrated password length=%d was not verifiable: %v", len(test.password), err)
			}
			loginWithPasswordThroughHTTP(t, handler, test.username, test.password, "auth-migrated-"+strings.ReplaceAll(test.name, " ", "-"))
		})
	}
}

func TestPostgresLegacyUpgradeRollsBackWhenSessionCreationFails(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	duplicateToken := uuid.NewString()
	if _, err := db.Exec(`
		INSERT INTO sessions(id, user_id, expires_at, auth_version)
		SELECT $1, id, clock_timestamp() + interval '1 hour', auth_version
		FROM users
		WHERE id = $2`, duplicateToken, fixture.complianceID); err != nil {
		t.Fatal(err)
	}
	originalDigest := sha256.Sum256([]byte("short"))
	originalHash := hex.EncodeToString(originalDigest[:])
	_, err := (auth.Repository{DB: db}).AuthenticateAccountAndCreateSession(context.Background(), auth.LoginCommand{
		Username: fixture.legacyShortUser, Password: "short", Token: duplicateToken,
		SessionTTL: time.Hour, Policy: auth.DefaultLoginPolicy(),
	})
	if !errors.Is(err, auth.ErrStoreUnavailable) {
		t.Fatalf("duplicate session error=%v", err)
	}
	var storedHash string
	if err := db.QueryRow(`SELECT password_hash FROM users WHERE id = $1`, fixture.legacyShortID).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash != originalHash {
		t.Fatalf("legacy hash changed despite rollback: %q", storedHash)
	}
	keyDigest := sha256.Sum256([]byte(fixture.legacyShortUser))
	var attempts int
	if err := db.QueryRow(`SELECT count(*) FROM auth_login_attempts WHERE username_key = $1`, hex.EncodeToString(keyDigest[:])).Scan(&attempts); err != nil {
		t.Fatal(err)
	}
	if attempts != 0 {
		t.Fatalf("rolled back login left %d attempt rows", attempts)
	}
}

func TestPostgresAuthenticationCancelsWhileWaitingForAccountLock(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	locker, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Rollback()
	var lockedID int64
	if err := locker.QueryRow(`SELECT id FROM users WHERE id = $1 FOR UPDATE`, fixture.operatorID).Scan(&lockedID); err != nil {
		t.Fatal(err)
	}

	handler := authHTTPServer(db)
	body := fmt.Sprintf(`{"username":%q,"password":%q}`, fixture.operatorUser, authIntegrationPassword)
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Request-ID", "auth-lock-deadline")
	ctx, cancel := context.WithTimeout(request.Context(), 250*time.Millisecond)
	defer cancel()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request.WithContext(ctx))
	assertAPIError(t, response, http.StatusGatewayTimeout, "deadline_exceeded", "auth-lock-deadline")

	var sessions int
	if err := db.QueryRow(`SELECT count(*) FROM sessions WHERE user_id = $1`, fixture.operatorID).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if sessions != 0 {
		t.Fatalf("deadline login persisted %d sessions", sessions)
	}
}

func TestPostgresAuthenticationSerializesConcurrentFailures(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	service := auth.NewService(auth.Repository{DB: db}, time.Hour)
	service.LoginPolicy = auth.LoginPolicy{MaxFailures: 2, Window: 10 * time.Minute, BlockFor: 5 * time.Minute}
	handler := Server{DB: db, Auth: service}.Handler()
	body := fmt.Sprintf(`{"username":%q,"password":"deliberately-wrong-password"}`, fixture.operatorUser)
	start := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			request := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("X-Request-ID", fmt.Sprintf("auth-concurrent-%d", index))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			responses <- response
		}(i)
	}
	close(start)
	wg.Wait()
	close(responses)
	statuses := map[int]int{}
	for response := range responses {
		statuses[response.Code]++
	}
	if statuses[http.StatusUnauthorized] != 1 || statuses[http.StatusTooManyRequests] != 1 {
		t.Fatalf("concurrent statuses=%v", statuses)
	}
	keyDigest := sha256.Sum256([]byte(fixture.operatorUser))
	var failures int
	var blocked bool
	if err := db.QueryRow(`
		SELECT failure_count, blocked_until > clock_timestamp()
		FROM auth_login_attempts
		WHERE username_key = $1`, hex.EncodeToString(keyDigest[:])).Scan(&failures, &blocked); err != nil {
		t.Fatal(err)
	}
	if failures != 2 || !blocked {
		t.Fatalf("failure state count=%d blocked=%v", failures, blocked)
	}
}

func TestPostgresAuthenticationCleanupUsesDatabaseCutoffAndSkipsLocks(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	const lockedToken = "c1992ae5-3d19-4585-9f28-8d173d47821f"
	const freeToken = "eca1d21c-aa7d-4693-b547-265f1b440817"
	for _, token := range []string{lockedToken, freeToken} {
		if _, err := db.Exec(`
			INSERT INTO sessions(id, user_id, expires_at, auth_version)
			SELECT $1, id, '2000-01-01T00:00:00Z', auth_version
			FROM users
			WHERE id = $2`, token, fixture.operatorID); err != nil {
			t.Fatal(err)
		}
	}
	attemptKey := sha256.Sum256([]byte("cleanup-attempt-" + fixture.operatorUser))
	if _, err := db.Exec(`
		INSERT INTO auth_login_attempts(username_key, window_started_at, failure_count, updated_at)
		VALUES ($1, '2000-01-01T00:00:00Z', 1, '2000-01-01T00:00:00Z')`, hex.EncodeToString(attemptKey[:])); err != nil {
		t.Fatal(err)
	}
	locker, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var token string
	if err := locker.QueryRow(`SELECT id::text FROM sessions WHERE id = $1 FOR UPDATE`, lockedToken).Scan(&token); err != nil {
		t.Fatal(err)
	}
	result, err := (auth.Repository{DB: db}).CleanupAuthenticationState(context.Background(), 20*365*24*time.Hour, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.Sessions != 1 || result.LoginAttempts != 1 {
		t.Fatalf("first cleanup=%#v", result)
	}
	if err := locker.Rollback(); err != nil {
		t.Fatal(err)
	}
	result, err = (auth.Repository{DB: db}).CleanupAuthenticationState(context.Background(), 20*365*24*time.Hour, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.Sessions != 1 || result.LoginAttempts != 0 {
		t.Fatalf("second cleanup=%#v", result)
	}
}

func TestPostgresAuthenticationHTTPPropagatesCanceledRequestContext(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	handler := authHTTPServer(db)
	body := fmt.Sprintf(`{"username":%q,"password":%q}`, fixture.complianceUser, authIntegrationPassword)
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Request-ID", "auth-canceled-context")
	ctx, cancel := context.WithCancel(request.Context())
	cancel()
	request = request.WithContext(ctx)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	assertAPIError(t, response, http.StatusRequestTimeout, "request_canceled", "auth-canceled-context")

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

func TestPostgresAuthenticationAccountVersionPreventsSessionRevival(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	service := auth.NewService(auth.Repository{DB: db}, time.Hour)
	handler := Server{DB: db, Auth: service}.Handler()
	versionLogin := loginThroughHTTP(t, handler, fixture.complianceUser, "auth-version-login")
	if _, err := db.Exec(`UPDATE users SET auth_version = auth_version + 1 WHERE id = $1`, fixture.complianceID); err != nil {
		t.Fatal(err)
	}
	var revokedAt sql.NullTime
	var sessionVersion, accountVersion int64
	if err := db.QueryRow(`
		SELECT s.revoked_at, s.auth_version, u.auth_version
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.id = $1`, versionLogin.AccessToken).Scan(&revokedAt, &sessionVersion, &accountVersion); err != nil {
		t.Fatal(err)
	}
	if revokedAt.Valid || sessionVersion == accountVersion {
		t.Fatalf("version fence setup revoked=%v session=%d account=%d", revokedAt.Valid, sessionVersion, accountVersion)
	}
	stale := authRequest(t, handler, http.MethodGet, "/v1/auth/session", "", versionLogin.AccessToken, "auth-version-stale")
	assertAPIError(t, stale, http.StatusUnauthorized, "session_revoked", "auth-version-stale")

	login := loginThroughHTTP(t, handler, fixture.complianceUser, "auth-version-active-login")

	if err := service.SetAccountActive(context.Background(), fixture.complianceID, false); err != nil {
		t.Fatal(err)
	}
	disabled := authRequest(t, handler, http.MethodGet, "/v1/auth/session", "", login.AccessToken, "auth-version-disabled")
	assertAPIError(t, disabled, http.StatusUnauthorized, "session_revoked", "auth-version-disabled")
	if err := service.SetAccountActive(context.Background(), fixture.complianceID, true); err != nil {
		t.Fatal(err)
	}
	reenabled := authRequest(t, handler, http.MethodGet, "/v1/auth/session", "", login.AccessToken, "auth-version-reenabled")
	assertAPIError(t, reenabled, http.StatusUnauthorized, "session_revoked", "auth-version-reenabled")

	newLogin := loginThroughHTTP(t, handler, fixture.complianceUser, "auth-version-new-login")
	if err := service.RevokeAllSessions(context.Background(), fixture.complianceID); err != nil {
		t.Fatal(err)
	}
	revoked := authRequest(t, handler, http.MethodGet, "/v1/auth/session", "", newLogin.AccessToken, "auth-version-revoke-all")
	assertAPIError(t, revoked, http.StatusUnauthorized, "session_revoked", "auth-version-revoke-all")
}

func TestPostgresAuthenticationRateLimitPersistsAcrossHandlers(t *testing.T) {
	db := httpIntegrationDB(t)
	fixture := seedAuthHTTPFixture(t, db)
	service := auth.NewService(auth.Repository{DB: db}, time.Hour)
	service.LoginPolicy = auth.LoginPolicy{MaxFailures: 2, Window: 10 * time.Minute, BlockFor: 5 * time.Minute}
	handler := Server{DB: db, Auth: service}.Handler()
	body := fmt.Sprintf(`{"username":%q,"password":"deliberately-wrong-password"}`, fixture.operatorUser)

	first := authRequest(t, handler, http.MethodPost, "/v1/auth/login", body, "", "auth-rate-first")
	assertAPIError(t, first, http.StatusUnauthorized, "invalid_credentials", "auth-rate-first")
	second := authRequest(t, handler, http.MethodPost, "/v1/auth/login", body, "", "auth-rate-second")
	assertAPIError(t, second, http.StatusTooManyRequests, "too_many_attempts", "auth-rate-second")
	if second.Header().Get("Retry-After") != "300" {
		t.Fatalf("retry-after=%q", second.Header().Get("Retry-After"))
	}

	replacement := auth.NewService(auth.Repository{DB: db}, time.Hour)
	replacement.LoginPolicy = service.LoginPolicy
	replacementHandler := Server{DB: db, Auth: replacement}.Handler()
	blockedBody := fmt.Sprintf(`{"username":%q,"password":%q}`, fixture.operatorUser, authIntegrationPassword)
	blocked := authRequest(t, replacementHandler, http.MethodPost, "/v1/auth/login", blockedBody, "", "auth-rate-persisted")
	assertAPIError(t, blocked, http.StatusTooManyRequests, "too_many_attempts", "auth-rate-persisted")

	keyDigest := sha256.Sum256([]byte(fixture.operatorUser))
	if _, err := db.Exec(`
		UPDATE auth_login_attempts
		SET blocked_until = clock_timestamp() - interval '1 second',
		    window_started_at = clock_timestamp() - interval '20 minutes'
		WHERE username_key = $1`, hex.EncodeToString(keyDigest[:])); err != nil {
		t.Fatal(err)
	}
	resumed := authRequest(t, replacementHandler, http.MethodPost, "/v1/auth/login", blockedBody, "", "auth-rate-resumed")
	if resumed.Code != http.StatusCreated {
		t.Fatalf("resumed status=%d body=%s", resumed.Code, resumed.Body.String())
	}
}

func TestAuthenticationHTTPProtocolBoundaries(t *testing.T) {
	handler := Server{}.Handler()

	wrongMethod := authRequest(t, handler, http.MethodGet, "/v1/auth/login", "", "", "auth-method")
	assertAPIError(t, wrongMethod, http.StatusMethodNotAllowed, "method_not_allowed", "auth-method")
	if wrongMethod.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("allow=%q", wrongMethod.Header().Get("Allow"))
	}

	missingTypeRequest := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"username":"operator","password":"a-strong-password"}`))
	missingTypeRequest.Header.Set("X-Request-ID", "auth-content-type")
	missingType := httptest.NewRecorder()
	handler.ServeHTTP(missingType, missingTypeRequest)
	assertAPIError(t, missingType, http.StatusUnsupportedMediaType, "unsupported_media_type", "auth-content-type")

	trailing := authRequest(t, handler, http.MethodPost, "/v1/auth/login", `{"username":"operator","password":"a-strong-password"} {}`, "", "auth-trailing-json")
	assertAPIError(t, trailing, http.StatusBadRequest, "invalid_json", "auth-trailing-json")

	oversized := authRequest(t, handler, http.MethodPost, "/v1/auth/login", strings.Repeat("x", loginBodyLimit+1), "", "auth-large-body")
	assertAPIError(t, oversized, http.StatusRequestEntityTooLarge, "body_too_large", "auth-large-body")

	unauthorized := authRequest(t, handler, http.MethodGet, "/v1/auth/session", "", "", "auth-challenge")
	assertAPIError(t, unauthorized, http.StatusUnauthorized, "unauthorized", "auth-challenge")
	if unauthorized.Header().Get("WWW-Authenticate") == "" {
		t.Fatal("bearer challenge missing")
	}
}
