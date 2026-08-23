package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"github.com/vance1852/gofire/internal/auth"
	"github.com/vance1852/gofire/internal/burn"
	"github.com/vance1852/gofire/internal/emission"
	"github.com/vance1852/gofire/internal/maintenance"
	"github.com/vance1852/gofire/internal/platform"
	"net/http"
	"strconv"
	"time"
)

type Server struct {
	DB          *sql.DB
	Auth        auth.Service
	Burn        *burn.Service
	Maintenance *maintenance.Service
}

const emissionBodyLimit = 8 * 1024

func (s Server) Handler() http.Handler {
	mux := http.NewServeMux()
	health := platform.HealthHandler(s.DB)
	mux.Handle("/healthz", health)
	mux.Handle("/readyz", health)
	authentication := auth.Middleware{Service: s.Auth}
	mux.Handle("/v1/auth/login", NoCache(MethodRoute(http.MethodPost, JSONBody(loginBodyLimit, http.HandlerFunc(s.login)))))
	mux.Handle("/v1/auth/session", NoCache(MethodRoute(http.MethodGet, authentication.Authenticate(http.HandlerFunc(s.currentSession)))))
	mux.Handle("/v1/auth/logout", NoCache(MethodRoute(http.MethodPost, authentication.Authenticate(http.HandlerFunc(s.logout)))))
	emissionHandler := authentication.Authenticate(auth.RequireRole(
		MethodRoute(http.MethodPost, JSONBody(emissionBodyLimit, http.HandlerFunc(s.recordEmission))),
		auth.RoleCompliance,
		auth.RoleAdmin,
	))
	mux.Handle("/v1/batches/{batchID}/emissions", emissionHandler)
	burnHandler := authentication.Authenticate(auth.RequireRole(
		MethodRoute(http.MethodPost, JSONBody(8*1024, http.HandlerFunc(s.transitionBatch))),
		auth.RoleOperator,
		auth.RoleAdmin,
	))
	mux.Handle("/v1/batches/{batchID}/transition", burnHandler)
	mux.Handle("/v1/batches/{batchID}/complete", authentication.Authenticate(auth.RequireRole(
		MethodRoute(http.MethodPost, JSONBody(8*1024, http.HandlerFunc(s.completeBatch))),
		auth.RoleOperator,
		auth.RoleAdmin,
	)))
	mux.Handle("/v1/batches/{batchID}/abort", authentication.Authenticate(auth.RequireRole(
		MethodRoute(http.MethodPost, JSONBody(8*1024, http.HandlerFunc(s.abortBatch))),
		auth.RoleOperator,
		auth.RoleAdmin,
	)))
	maintenanceHandler := authentication.Authenticate(auth.RequireRole(
		MethodRoute(http.MethodPost, JSONBody(16*1024, http.HandlerFunc(s.createMaintenanceWorkOrder))),
		auth.RoleMaintenance,
		auth.RoleAdmin,
	))
	mux.Handle("/v1/maintenance/work-orders", maintenanceHandler)
	maintenanceReadHandler := authentication.Authenticate(auth.RequireRole(
		MethodRoute(http.MethodGet, http.HandlerFunc(s.getMaintenanceWorkOrder)),
		auth.RoleMaintenance,
		auth.RoleAdmin,
	))
	mux.Handle("/v1/maintenance/work-orders/{workOrderID}", maintenanceReadHandler)
	maintenanceTransitionHandler := authentication.Authenticate(auth.RequireRole(
		MethodRoute(http.MethodPost, JSONBody(8*1024, http.HandlerFunc(s.transitionMaintenanceWorkOrder))),
		auth.RoleMaintenance,
		auth.RoleAdmin,
	))
	mux.Handle("/v1/maintenance/work-orders/{workOrderID}/{action}", maintenanceTransitionHandler)
	return platform.RequestIDMiddleware(recoverer(mux))
}
func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recover() != nil {
				platform.WriteError(w, r, 500, "internal_error", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type transitionRequest struct {
	Version int64       `json:"version"`
	Next    burn.Status `json:"next"`
}

func (s Server) transitionBatch(w http.ResponseWriter, r *http.Request) {
	service, err := s.burnService()
	if err != nil {
		platform.WriteError(w, r, http.StatusServiceUnavailable, "burn_unavailable", "burn service is unavailable")
		return
	}
	var in transitionRequest
	if err := DecodeBody(r, &in); err != nil {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request")
		return
	}
	batchID, err := parseBatchID(r)
	if err != nil {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_batch", "batch id is invalid")
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	out, err := service.Move(r.Context(), burn.Actor{UserID: principal.UserID, PlantID: principal.PlantID, Role: burn.ActorRole(principal.Role)}, batchID, in.Version, in.Next)
	if err != nil {
		MapError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

type versionRequest struct {
	Version int64 `json:"version"`
}

type abortRequest struct {
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
}

func (s Server) completeBatch(w http.ResponseWriter, r *http.Request) {
	service, err := s.burnService()
	if err != nil {
		platform.WriteError(w, r, http.StatusServiceUnavailable, "burn_unavailable", "burn service is unavailable")
		return
	}
	var in versionRequest
	if err := DecodeBody(r, &in); err != nil {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request")
		return
	}
	batchID, err := parseBatchID(r)
	if err != nil {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_batch", "batch id is invalid")
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	out, err := service.Complete(r.Context(), burn.Actor{UserID: principal.UserID, PlantID: principal.PlantID, Role: burn.ActorRole(principal.Role)}, batchID, in.Version)
	if err != nil {
		MapError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

func (s Server) abortBatch(w http.ResponseWriter, r *http.Request) {
	service, err := s.burnService()
	if err != nil {
		platform.WriteError(w, r, http.StatusServiceUnavailable, "burn_unavailable", "burn service is unavailable")
		return
	}
	var in abortRequest
	if err := DecodeBody(r, &in); err != nil {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request")
		return
	}
	batchID, err := parseBatchID(r)
	if err != nil {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_batch", "batch id is invalid")
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	out, job, err := service.Abort(r.Context(), burn.Actor{UserID: principal.UserID, PlantID: principal.PlantID, Role: burn.ActorRole(principal.Role)}, batchID, in.Version, in.Reason)
	if err != nil {
		MapError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"batch": out, "recovery_job": job})
}

func (s Server) burnService() (*burn.Service, error) {
	if s.Burn != nil {
		return s.Burn, nil
	}
	return burn.NewService(burn.Repository{DB: s.DB}, 0)
}

func parseBatchID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("batchID"), 10, 64)
	if err != nil || id < 1 {
		return 0, errors.New("invalid batch id")
	}
	return id, nil
}

type createMaintenanceWorkOrderRequest struct {
	AssetCode string                         `json:"asset_code"`
	Priority  maintenance.Priority           `json:"priority"`
	DueAt     *time.Time                     `json:"due_at"`
	Checks    []maintenance.CheckRequirement `json:"checks"`
	Parts     []maintenance.PartRequirement  `json:"parts"`
}

type maintenanceWorkOrderRequest struct {
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
}

func (s Server) maintenanceService() (*maintenance.Service, error) {
	if s.Maintenance != nil {
		return s.Maintenance, nil
	}
	return maintenance.NewService(maintenance.Repository{DB: s.DB})
}

func maintenanceActor(r *http.Request) (maintenance.Actor, bool) {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		return maintenance.Actor{}, false
	}
	return maintenance.Actor{UserID: principal.UserID, PlantID: principal.PlantID, Role: maintenance.ActorRole(principal.Role)}, true
}

func parseMaintenanceWorkOrderID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("workOrderID"), 10, 64)
	if err != nil || id < 1 {
		return 0, errors.New("invalid maintenance work order id")
	}
	return id, nil
}

func (s Server) createMaintenanceWorkOrder(w http.ResponseWriter, r *http.Request) {
	service, err := s.maintenanceService()
	if err != nil {
		MapError(w, r, err)
		return
	}
	actor, ok := maintenanceActor(r)
	if !ok {
		platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var in createMaintenanceWorkOrderRequest
	if err := DecodeBody(r, &in); err != nil {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request")
		return
	}
	order, err := service.Create(r.Context(), actor, maintenance.CreateWorkOrderInput{
		AssetCode: in.AssetCode, Priority: in.Priority, DueAt: in.DueAt,
		RequestID: platform.RequestID(r.Context()), Checks: in.Checks, Parts: in.Parts,
	})
	if err != nil {
		MapError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusCreated, order)
}

func (s Server) getMaintenanceWorkOrder(w http.ResponseWriter, r *http.Request) {
	service, err := s.maintenanceService()
	if err != nil {
		MapError(w, r, err)
		return
	}
	actor, ok := maintenanceActor(r)
	if !ok {
		platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	id, err := parseMaintenanceWorkOrderID(r)
	if err != nil {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_work_order", "work order id is invalid")
		return
	}
	order, err := service.WorkOrder(r.Context(), actor, id)
	if err != nil {
		MapError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, order)
}

func (s Server) transitionMaintenanceWorkOrder(w http.ResponseWriter, r *http.Request) {
	service, err := s.maintenanceService()
	if err != nil {
		MapError(w, r, err)
		return
	}
	actor, ok := maintenanceActor(r)
	if !ok {
		platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	id, err := parseMaintenanceWorkOrderID(r)
	if err != nil {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_work_order", "work order id is invalid")
		return
	}
	var in maintenanceWorkOrderRequest
	if err := DecodeBody(r, &in); err != nil {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request")
		return
	}
	input := maintenance.MoveWorkOrderInput{WorkOrderID: id, ExpectedVersion: in.Version, RequestID: platform.RequestID(r.Context()), Reason: in.Reason}
	var order maintenance.WorkOrder
	switch r.PathValue("action") {
	case "start":
		order, err = service.Start(r.Context(), actor, input)
	case "complete":
		order, err = service.Complete(r.Context(), actor, input)
	default:
		platform.WriteError(w, r, http.StatusNotFound, "not_found", "maintenance action not found")
		return
	}
	if err != nil {
		MapError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, order)
}
func (s Server) emission(w http.ResponseWriter, r *http.Request) {
	value, _ := strconv.ParseFloat(r.URL.Query().Get("value"), 64)
	limit, _ := strconv.ParseFloat(r.URL.Query().Get("limit"), 64)
	v, err := emission.Evaluate(emission.Sample{Pollutant: r.URL.Query().Get("pollutant"), Unit: r.URL.Query().Get("unit"), Value: value, Limit: limit})
	if err != nil {
		platform.WriteError(w, r, 400, "invalid_sample", err.Error())
		return
	}
	platform.WriteJSON(w, 200, map[string]string{"verdict": string(v)})
}

type recordEmissionRequest struct {
	Pollutant string  `json:"pollutant"`
	Unit      string  `json:"unit"`
	Value     float64 `json:"value"`
}

type recordEmissionResponse struct {
	ID         int64            `json:"id"`
	LimitID    int64            `json:"limit_id"`
	AlertID    int64            `json:"alert_id,omitempty"`
	Verdict    emission.Verdict `json:"verdict"`
	LimitValue float64          `json:"limit_value"`
	SampledAt  time.Time        `json:"sampled_at"`
	Replayed   bool             `json:"replayed"`
}

func (s Server) recordEmission(w http.ResponseWriter, r *http.Request) {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	batchID, err := strconv.ParseInt(r.PathValue("batchID"), 10, 64)
	if err != nil || batchID < 1 {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_batch", "batch id is invalid")
		return
	}
	var in recordEmissionRequest
	if err := DecodeBody(r, &in); err != nil {
		if errors.Is(err, ErrRequestBodyTooLarge) {
			platform.WriteError(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "request body is too large")
			return
		}
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request")
		return
	}
	service := emission.MonitorService{Store: emission.Repository{DB: s.DB}}
	result, err := service.RecordSample(r.Context(), emission.RecordCommand{
		Actor: emission.Actor{
			UserID:  principal.UserID,
			PlantID: principal.PlantID,
			Role:    string(principal.Role),
		},
		BatchID:    batchID,
		RequestID:  platform.RequestID(r.Context()),
		RequestKey: r.Header.Get("Idempotency-Key"),
		Pollutant:  in.Pollutant,
		Unit:       in.Unit,
		Value:      in.Value,
	})
	if err != nil {
		MapError(w, r, err)
		return
	}
	status := http.StatusCreated
	if result.Replayed {
		status = http.StatusOK
	}
	platform.WriteJSON(w, status, recordEmissionResponse{
		ID:         result.ID,
		LimitID:    result.LimitID,
		AlertID:    result.AlertID,
		Verdict:    result.Verdict,
		LimitValue: result.LimitValue,
		SampledAt:  result.SampledAt,
		Replayed:   result.Replayed,
	})
}
func (s Server) Shutdown(ctx context.Context) error { return nil }
