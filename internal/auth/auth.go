package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"github.com/google/uuid"
	"github.com/vance1852/gofire/internal/platform"
	"net/http"
	"time"
)

type Role string

const (
	RoleOperator    Role = "operator"
	RoleCompliance  Role = "compliance"
	RoleMaintenance Role = "maintenance"
	RoleAdmin       Role = "admin"
)

type Principal struct {
	UserID, PlantID int64
	Username        string
	Role            Role
}
type Service struct {
	DB         *sql.DB
	SessionTTL time.Duration
}

func HashPassword(value string) string {
	h := sha256.Sum256([]byte(value))
	return hex.EncodeToString(h[:])
}
func (s Service) Login(ctx context.Context, username, password string) (string, Principal, error) {
	var p Principal
	var hash string
	err := s.DB.QueryRowContext(ctx, `SELECT id,plant_id,username,role,password_hash FROM users WHERE username=$1 AND active`, username).Scan(&p.UserID, &p.PlantID, &p.Username, &p.Role, &hash)
	if err != nil || hash != HashPassword(password) {
		return "", Principal{}, fmt.Errorf("invalid credentials")
	}
	token := uuid.New()
	_, err = s.DB.ExecContext(ctx, `INSERT INTO sessions(id,user_id,expires_at) VALUES($1,$2,$3)`, token, p.UserID, time.Now().Add(s.SessionTTL))
	return token.String(), p, err
}
func (s Service) Logout(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET revoked_at=now() WHERE id=$1 AND revoked_at IS NULL`, token)
	return err
}
func (s Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	var p Principal
	err := s.DB.QueryRowContext(ctx, `SELECT u.id,u.plant_id,u.username,u.role FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.id=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND u.active`, token).Scan(&p.UserID, &p.PlantID, &p.Username, &p.Role)
	return p, err
}
func RequireRole(next http.Handler, allowed ...Role) http.Handler {
	set := map[Role]bool{}
	for _, r := range allowed {
		set[r] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := r.Context().Value(principalKey{}).(Principal)
		if !ok || !set[p.Role] {
			platform.WriteError(w, r, http.StatusForbidden, "forbidden", "permission denied")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type principalKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
