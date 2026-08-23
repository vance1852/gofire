package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
