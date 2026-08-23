package httpapi

import (
	"errors"
	"github.com/vance1852/gofire/internal/platform"
	"net/http"
)

func MapError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, platform.ErrNotFound):
		platform.WriteError(w, r, 404, "not_found", "resource not found")
	case errors.Is(err, platform.ErrConflict):
		platform.WriteError(w, r, 409, "conflict", "resource conflict")
	case errors.Is(err, platform.ErrUnauthorized):
		platform.WriteError(w, r, 401, "unauthorized", "authentication required")
	default:
		platform.WriteError(w, r, 500, "internal_error", "internal server error")
	}
}
