package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/vance1852/gofire/internal/auth"
	"github.com/vance1852/gofire/internal/burn"
	"github.com/vance1852/gofire/internal/emission"
	"github.com/vance1852/gofire/internal/platform"
	"net/http"
	"strconv"
	"time"
)

type Server struct {
	DB   *sql.DB
	Auth auth.Service
}

func (s Server) Handler() http.Handler {
	mux := http.NewServeMux()
	health := platform.HealthHandler(s.DB)
	mux.Handle("/healthz", health)
	mux.Handle("/readyz", health)
	mux.HandleFunc("/v1/batches/transition", s.transitionBatch)
	authentication := auth.Middleware{Service: s.Auth}
	mux.Handle("/v1/auth/login", NoCache(MethodRoute(http.MethodPost, JSONBody(loginBodyLimit, http.HandlerFunc(s.login)))))
	mux.Handle("/v1/auth/session", NoCache(MethodRoute(http.MethodGet, authentication.Authenticate(http.HandlerFunc(s.currentSession)))))
	mux.Handle("/v1/auth/logout", NoCache(MethodRoute(http.MethodPost, authentication.Authenticate(http.HandlerFunc(s.logout)))))
	emissionHandler := authentication.Authenticate(auth.RequireRole(http.HandlerFunc(s.recordEmission), auth.RoleCompliance, auth.RoleAdmin))
	mux.Handle("/v1/batches/{batchID}/emissions", emissionHandler)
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
	Batch burn.Batch  `json:"batch"`
	Next  burn.Status `json:"next"`
}

func (s Server) transitionBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		platform.WriteError(w, r, 405, "method_not_allowed", "method not allowed")
		return
	}
	var in transitionRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		platform.WriteError(w, r, 400, "invalid_json", "invalid request")
		return
	}
	out, err := burn.Advance(in.Batch, in.Next, time.Now())
	if err != nil {
		if errors.Is(err, platform.ErrInvalidState) {
			platform.WriteError(w, r, 409, "invalid_state", err.Error())
		} else {
			platform.WriteError(w, r, 400, "invalid_transition", err.Error())
		}
		return
	}
	platform.WriteJSON(w, 200, out)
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
	ID        int64            `json:"id"`
	Verdict   emission.Verdict `json:"verdict"`
	SampledAt time.Time        `json:"sampled_at"`
}

func (s Server) recordEmission(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		platform.WriteError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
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
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request")
		return
	}
	service := emission.MonitorService{Store: emission.Repository{DB: s.DB}}
	result, err := service.RecordSample(r.Context(), principal.PlantID, batchID, in.Pollutant, in.Unit, in.Value)
	if err != nil {
		MapError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusCreated, recordEmissionResponse{ID: result.ID, Verdict: result.Verdict, SampledAt: result.SampledAt})
}
func (s Server) Shutdown(ctx context.Context) error { return nil }
