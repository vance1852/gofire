package httpapi

import (
	"context"
	"errors"
	"github.com/vance1852/gofire/internal/burn"
	"github.com/vance1852/gofire/internal/emission"
	"github.com/vance1852/gofire/internal/maintenance"
	"github.com/vance1852/gofire/internal/platform"
	"net/http"
)

func MapError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, context.Canceled):
		platform.WriteError(w, r, http.StatusRequestTimeout, "request_canceled", "request was canceled")
	case errors.Is(err, context.DeadlineExceeded):
		platform.WriteError(w, r, http.StatusGatewayTimeout, "deadline_exceeded", "request deadline exceeded")
	case errors.Is(err, platform.ErrNotFound):
		platform.WriteError(w, r, 404, "not_found", "resource not found")
	case errors.Is(err, platform.ErrConflict):
		platform.WriteError(w, r, 409, "conflict", "resource conflict")
	case errors.Is(err, platform.ErrUnauthorized):
		platform.WriteError(w, r, 401, "unauthorized", "authentication required")
	case errors.Is(err, emission.ErrInvalidUnit):
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_unit", "emission unit is not valid for the pollutant")
	case errors.Is(err, emission.ErrInvalidValue), errors.Is(err, emission.ErrInvalidRequest):
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_emission", "emission request is invalid")
	case errors.Is(err, emission.ErrLimitNotConfigured):
		platform.WriteError(w, r, http.StatusUnprocessableEntity, "limit_not_configured", "no active emission limit is configured")
	case errors.Is(err, emission.ErrBatchNotFound):
		platform.WriteError(w, r, http.StatusNotFound, "batch_not_found", "batch not found")
	case errors.Is(err, emission.ErrBatchNotActive):
		platform.WriteError(w, r, http.StatusConflict, "batch_not_active", "batch is not accepting emission samples")
	case errors.Is(err, emission.ErrForbidden):
		platform.WriteError(w, r, http.StatusForbidden, "forbidden", "permission denied")
	case errors.Is(err, emission.ErrRequestConflict):
		platform.WriteError(w, r, http.StatusConflict, "request_conflict", "request key was already used for another emission sample")
	case errors.Is(err, emission.ErrStoreUnavailable):
		platform.WriteError(w, r, http.StatusServiceUnavailable, "store_unavailable", "emission store unavailable")
	case errors.Is(err, burn.ErrBatchNotFound), errors.Is(err, burn.ErrRecoveryNotFound), errors.Is(err, burn.ErrAlarmNotFound):
		platform.WriteError(w, r, http.StatusNotFound, "burn_not_found", "burn resource was not found")
	case errors.Is(err, burn.ErrActorForbidden):
		platform.WriteError(w, r, http.StatusForbidden, "forbidden", "permission denied")
	case errors.Is(err, burn.ErrBatchVersionConflict), errors.Is(err, burn.ErrBatchStateConflict),
		errors.Is(err, burn.ErrAlarmVersionConflict), errors.Is(err, burn.ErrRecoveryConflict),
		errors.Is(err, burn.ErrCriticalAlarmActive), errors.Is(err, burn.ErrRecoveryLeaseMismatch),
		errors.Is(err, burn.ErrRecoveryLeaseExpired):
		platform.WriteError(w, r, http.StatusConflict, "burn_conflict", "burn state has changed")
	case errors.Is(err, burn.ErrLifecycleCommandRequired):
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_burn_command", "the requested lifecycle command is not valid")
	case errors.Is(err, maintenance.ErrInvalidInput):
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_maintenance_request", "maintenance request is invalid")
	case errors.Is(err, maintenance.ErrActorForbidden):
		platform.WriteError(w, r, http.StatusForbidden, "forbidden", "permission denied")
	case errors.Is(err, maintenance.ErrWorkOrderNotFound), errors.Is(err, maintenance.ErrAssetNotFound), errors.Is(err, maintenance.ErrCheckNotFound):
		platform.WriteError(w, r, http.StatusNotFound, "maintenance_not_found", "maintenance resource was not found")
	case errors.Is(err, maintenance.ErrWorkOrderVersion), errors.Is(err, maintenance.ErrWorkOrderState),
		errors.Is(err, maintenance.ErrOwnerMismatch), errors.Is(err, maintenance.ErrTechnicianUnavailable),
		errors.Is(err, maintenance.ErrPartsUnavailable), errors.Is(err, maintenance.ErrChecksIncomplete),
		errors.Is(err, maintenance.ErrPartStockVersion), errors.Is(err, maintenance.ErrLeaseLost):
		platform.WriteError(w, r, http.StatusConflict, "maintenance_conflict", "maintenance state has changed")
	case errors.Is(err, maintenance.ErrRepositoryUnavailable):
		platform.WriteError(w, r, http.StatusServiceUnavailable, "store_unavailable", "maintenance store unavailable")
	default:
		platform.WriteError(w, r, 500, "internal_error", "internal server error")
	}
}
