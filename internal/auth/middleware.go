package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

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
			writeUnauthorized(w, r, "unauthorized", "authentication required")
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
			writeUnauthorized(w, r, "unauthorized", "authentication required")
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
	case errors.Is(err, context.Canceled):
		platform.WriteError(w, r, http.StatusRequestTimeout, "request_canceled", "request was canceled")
	case errors.Is(err, context.DeadlineExceeded):
		platform.WriteError(w, r, http.StatusGatewayTimeout, "deadline_exceeded", "authentication deadline exceeded")
	case errors.Is(err, ErrRateLimited):
		var limited RateLimitError
		retryAfter := time.Minute
		if errors.As(err, &limited) && limited.RetryAfter > 0 {
			retryAfter = limited.RetryAfter
		}
		seconds := int64((retryAfter + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		platform.WriteError(w, r, http.StatusTooManyRequests, "too_many_attempts", "too many authentication attempts")
	case errors.Is(err, ErrInvalidCredentials):
		writeUnauthorized(w, r, "invalid_credentials", "username or password is incorrect")
	case errors.Is(err, ErrSessionExpired):
		writeUnauthorized(w, r, "session_expired", "session has expired")
	case errors.Is(err, ErrSessionRevoked):
		writeUnauthorized(w, r, "session_revoked", "session has been revoked")
	case errors.Is(err, ErrAccountInactive):
		platform.WriteError(w, r, http.StatusForbidden, "account_inactive", "account is inactive")
	case errors.Is(err, ErrSessionNotFound):
		writeUnauthorized(w, r, "unauthorized", "authentication required")
	case errors.Is(err, ErrStoreUnavailable):
		platform.WriteError(w, r, http.StatusServiceUnavailable, "auth_unavailable", "authentication service is unavailable")
	default:
		platform.WriteError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func writeUnauthorized(w http.ResponseWriter, r *http.Request, code, message string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="gofire"`)
	platform.WriteError(w, r, http.StatusUnauthorized, code, message)
}

func CanManageEmissions(p Principal) bool   { return p.Role == RoleCompliance || p.Role == RoleAdmin }
func CanOperateFurnace(p Principal) bool    { return p.Role == RoleOperator || p.Role == RoleAdmin }
func CanManageMaintenance(p Principal) bool { return p.Role == RoleMaintenance || p.Role == RoleAdmin }
