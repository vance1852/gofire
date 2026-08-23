package auth

import (
	"net/http"
	"strings"
)

type Middleware struct{ Service Service }

func (m Middleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		p, err := m.Service.Authenticate(r.Context(), strings.TrimSpace(strings.TrimPrefix(header, "Bearer ")))
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}
func CanManageEmissions(p Principal) bool   { return p.Role == RoleCompliance || p.Role == RoleAdmin }
func CanOperateFurnace(p Principal) bool    { return p.Role == RoleOperator || p.Role == RoleAdmin }
func CanManageMaintenance(p Principal) bool { return p.Role == RoleMaintenance || p.Role == RoleAdmin }
