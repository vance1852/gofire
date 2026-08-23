package auth

import (
	"github.com/vance1852/gofire/internal/platform"
	"net/http"
	"strings"
)

type Middleware struct{ Service Service }

func (m Middleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		p, err := m.Service.Authenticate(r.Context(), strings.TrimSpace(strings.TrimPrefix(header, "Bearer ")))
		if err != nil {
			platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}
func CanManageEmissions(p Principal) bool   { return p.Role == RoleCompliance || p.Role == RoleAdmin }
func CanOperateFurnace(p Principal) bool    { return p.Role == RoleOperator || p.Role == RoleAdmin }
func CanManageMaintenance(p Principal) bool { return p.Role == RoleMaintenance || p.Role == RoleAdmin }
