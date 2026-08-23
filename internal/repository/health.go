package repository

import (
	"context"
	"database/sql"
	"time"
)

type Health struct{ DB *sql.DB }

func (h Health) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return h.DB.PingContext(ctx)
}
func (h Health) Version(ctx context.Context) (string, error) {
	var version string
	err := h.DB.QueryRowContext(ctx, `SELECT version()`).Scan(&version)
	return version, err
}
