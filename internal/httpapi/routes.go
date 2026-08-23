package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vance1852/gofire/internal/platform"
	"io"
	"mime"
	"net/http"
)

var ErrRequestBodyTooLarge = errors.New("request body too large")

type ErrorEnvelope struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func JSONRoute(method string, fn func(http.ResponseWriter, *http.Request)) http.Handler {
	return MethodRoute(method, http.HandlerFunc(fn))
}

func MethodRoute(method string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			AllowMethods(w, method)
			platform.WriteError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func JSONBody(maxBytes int64, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			platform.WriteError(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type", "content type must be application/json")
			return
		}
		if maxBytes < 1 {
			platform.WriteError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
			return
		}
		if r.ContentLength > maxBytes {
			platform.WriteError(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "request body is too large")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
		next.ServeHTTP(w, r)
	})
}

func DecodeBody(r *http.Request, target any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return classifyBodyError(err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return fmt.Errorf("request body must contain one JSON value")
		}
		return classifyBodyError(err)
	}
	return nil
}

func classifyBodyError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return fmt.Errorf("%w: limit is %d bytes", ErrRequestBodyTooLarge, tooLarge.Limit)
	}
	return err
}
func WriteAccepted(w http.ResponseWriter, r *http.Request, id string) {
	platform.WriteJSON(w, http.StatusAccepted, map[string]string{"request_id": platform.RequestID(r.Context()), "operation_id": id})
}
