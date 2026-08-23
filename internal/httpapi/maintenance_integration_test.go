package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vance1852/gofire/internal/auth"
	"github.com/vance1852/gofire/internal/maintenance"
)

func TestMaintenanceHTTPWorkOrderLifecycleUsesAuthenticatedActor(t *testing.T) {
	db := httpIntegrationDB(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	var plantID, userID int64
	if err := db.QueryRow(`INSERT INTO plants(code,name) VALUES($1,'HTTP Maintenance Plant') RETURNING id`, "http-maintenance-"+suffix).Scan(&plantID); err != nil {
		t.Fatal(err)
	}
	password := mustPasswordHash(t, "maintenance-http-password")
	if err := db.QueryRow(`INSERT INTO users(plant_id,username,role,password_hash) VALUES($1,$2,'maintenance',$3) RETURNING id`, plantID, "maintenance-http-"+suffix, password).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	var assetID int64
	if err := db.QueryRow(`INSERT INTO maintenance_assets(plant_id,code,description) VALUES($1,$2,'HTTP test asset') RETURNING id`, plantID, "HTTP-ASSET-"+suffix).Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO maintenance_technicians(user_id,plant_id,active,max_active_orders) VALUES($1,$2,true,2)`, userID, plantID); err != nil {
		t.Fatal(err)
	}
	handler := Server{DB: db, Auth: auth.NewService(auth.Repository{DB: db}, time.Hour)}.Handler()
	login := httptest.NewRecorder()
	loginReq := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"username":"maintenance-http-`+suffix+`","password":"maintenance-http-password"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(login, loginReq)
	if login.Code != http.StatusCreated {
		t.Fatalf("login status=%d body=%s", login.Code, login.Body.String())
	}
	var loginBody loginResponse
	if err := json.Unmarshal(login.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	create := httptest.NewRecorder()
	createReq := httptest.NewRequest(http.MethodPost, "/v1/maintenance/work-orders", strings.NewReader(`{"asset_code":"HTTP-ASSET-`+suffix+`","priority":"high","checks":[{"key":"interlock","required":true}],"parts":[]}`))
	createReq.Header.Set("Authorization", "Bearer "+loginBody.AccessToken)
	createReq.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(create, createReq)
	if create.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	var order maintenance.WorkOrder
	if err := json.Unmarshal(create.Body.Bytes(), &order); err != nil {
		t.Fatal(err)
	}
	if order.ID < 1 || order.Status != maintenance.Open || order.PlantID != plantID {
		t.Fatalf("unexpected work order %#v", order)
	}
	start := httptest.NewRecorder()
	startReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/v1/maintenance/work-orders/%d/start", order.ID), strings.NewReader(fmt.Sprintf(`{"version":%d}`, order.Version)))
	startReq.Header.Set("Authorization", "Bearer "+loginBody.AccessToken)
	startReq.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(start, startReq)
	if start.Code != http.StatusConflict {
		t.Fatalf("unassigned start status=%d body=%s", start.Code, start.Body.String())
	}
}
