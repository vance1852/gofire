package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/vance1852/gofire/internal/platform"
)

type Authenticator interface {
	Authenticate(context.Context, string) (Principal, error)
}

type Middleware struct{ Service Authenticator }

func (m Middleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := BearerToken(r)
		if !ok || m.Service == nil {
			platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		p, err := m.Service.Authenticate(r.Context(), token)
		if err != nil {
			WriteHTTPError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}

func RequireRole(next http.Handler, allowed ...Role) http.Handler {
	roles := make(map[Role]struct{}, len(allowed))
	for _, role := range allowed {
		roles[role] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := PrincipalFromContext(r.Context())
		if !ok {
			platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		if _, ok := roles[principal.Role]; !ok {
			platform.WriteError(w, r, http.StatusForbidden, "forbidden", "permission denied")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func BearerToken(r *http.Request) (string, bool) {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}

func WriteHTTPError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		platform.WriteError(w, r, http.StatusUnauthorized, "invalid_credentials", "username or password is incorrect")
	case errors.Is(err, ErrSessionExpired):
		platform.WriteError(w, r, http.StatusUnauthorized, "session_expired", "session has expired")
	case errors.Is(err, ErrSessionRevoked):
		platform.WriteError(w, r, http.StatusUnauthorized, "session_revoked", "session has been revoked")
	case errors.Is(err, ErrAccountInactive):
		platform.WriteError(w, r, http.StatusForbidden, "account_inactive", "account is inactive")
	case errors.Is(err, ErrSessionNotFound):
		platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
	case errors.Is(err, ErrStoreUnavailable):
		platform.WriteError(w, r, http.StatusServiceUnavailable, "auth_unavailable", "authentication service is unavailable")
	default:
		platform.WriteError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}
func CanManageEmissions(p Principal) bool   { return p.Role == RoleCompliance || p.Role == RoleAdmin }
func CanOperateFurnace(p Principal) bool    { return p.Role == RoleOperator || p.Role == RoleAdmin }
func CanManageMaintenance(p Principal) bool { return p.Role == RoleMaintenance || p.Role == RoleAdmin }
