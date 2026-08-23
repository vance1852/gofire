package httpapi

import (
	"errors"
	"github.com/vance1852/gofire/internal/emission"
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
	case errors.Is(err, emission.ErrInvalidUnit):
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_unit", "emission unit is not valid for the pollutant")
	case errors.Is(err, emission.ErrLimitNotConfigured):
		platform.WriteError(w, r, http.StatusUnprocessableEntity, "limit_not_configured", "no active emission limit is configured")
	case errors.Is(err, emission.ErrBatchNotFound):
		platform.WriteError(w, r, http.StatusNotFound, "batch_not_found", "batch not found")
	case errors.Is(err, emission.ErrStoreUnavailable):
		platform.WriteError(w, r, http.StatusServiceUnavailable, "store_unavailable", "emission store unavailable")
	default:
		platform.WriteError(w, r, 500, "internal_error", "internal server error")
	}
}
