package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestResponseHelpers(t *testing.T) {
	w := httptest.NewRecorder()
	AllowMethods(w, "GET", "POST")
	CachePrivate(w)
	if w.Header().Get("Allow") != "GET, POST" || !RequestAccepted(201) {
		t.Fatal("response helper failed")
	}
}
