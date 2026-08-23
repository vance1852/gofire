package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestJSONRouteMethod(t *testing.T) {
	called := false
	h := JSONRoute(http.MethodPost, func(http.ResponseWriter, *http.Request) { called = true })
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusMethodNotAllowed || called {
		t.Fatal("method guard failed")
	}
	if res.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("allow=%q", res.Header().Get("Allow"))
	}
}
