package httpapi

import (
	"encoding/json"
	"github.com/vance1852/gofire/internal/platform"
	"net/http"
)

type ErrorEnvelope struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func JSONRoute(method string, fn func(http.ResponseWriter, *http.Request)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			platform.WriteError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
			return
		}
		fn(w, r)
	})
}
func DecodeBody(r *http.Request, target any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
func WriteAccepted(w http.ResponseWriter, r *http.Request, id string) {
	platform.WriteJSON(w, http.StatusAccepted, map[string]string{"request_id": platform.RequestID(r.Context()), "operation_id": id})
}
