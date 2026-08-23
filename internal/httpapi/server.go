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
func (s Server) Shutdown(ctx context.Context) error { return nil }
