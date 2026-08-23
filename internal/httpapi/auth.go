package httpapi

import (
	"net/http"
	"time"

	"github.com/vance1852/gofire/internal/auth"
	"github.com/vance1852/gofire/internal/platform"
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type authenticatedUserResponse struct {
	ID        int64     `json:"id"`
	PlantID   int64     `json:"plant_id"`
	Username  string    `json:"username"`
	Role      auth.Role `json:"role"`
	ExpiresAt time.Time `json:"expires_at"`
}

type loginResponse struct {
	AccessToken string                    `json:"access_token"`
	TokenType   string                    `json:"token_type"`
	ExpiresAt   time.Time                 `json:"expires_at"`
	User        authenticatedUserResponse `json:"user"`
}

func (s Server) login(w http.ResponseWriter, r *http.Request) {
	var input loginRequest
	if err := DecodeBody(r, &input); err != nil {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request")
		return
	}
	result, err := s.Auth.Login(r.Context(), input.Username, input.Password)
	if err != nil {
		auth.WriteHTTPError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusCreated, loginResponse{
		AccessToken: result.Token,
		TokenType:   "Bearer",
		ExpiresAt:   result.ExpiresAt,
		User:        userResponse(result.Principal),
	})
}

func (s Server) currentSession(w http.ResponseWriter, r *http.Request) {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"user": userResponse(principal)})
}

func (s Server) logout(w http.ResponseWriter, r *http.Request) {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if err := s.Auth.Logout(r.Context(), principal); err != nil {
		auth.WriteHTTPError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func userResponse(principal auth.Principal) authenticatedUserResponse {
	return authenticatedUserResponse{
		ID:        principal.UserID,
		PlantID:   principal.PlantID,
		Username:  principal.Username,
		Role:      principal.Role,
		ExpiresAt: principal.ExpiresAt,
	}
}
