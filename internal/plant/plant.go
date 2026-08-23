package plant

import (
	"context"
	"database/sql"
	"fmt"
)

type Plant struct {
	ID                   int64
	Code, Name, Timezone string
}
type Repository struct{ DB *sql.DB }

func (r Repository) Create(ctx context.Context, code, name, timezone string) (Plant, error) {
	var p Plant
	err := r.DB.QueryRowContext(ctx, `INSERT INTO plants(code,name,timezone) VALUES($1,$2,$3) RETURNING id,code,name,timezone`, code, name, timezone).Scan(&p.ID, &p.Code, &p.Name, &p.Timezone)
	return p, err
}
func (r Repository) Get(ctx context.Context, id int64) (Plant, error) {
	var p Plant
	err := r.DB.QueryRowContext(ctx, `SELECT id,code,name,timezone FROM plants WHERE id=$1`, id).Scan(&p.ID, &p.Code, &p.Name, &p.Timezone)
	if err == sql.ErrNoRows {
		return Plant{}, fmt.Errorf("plant: %w", err)
	}
	return p, err
}
