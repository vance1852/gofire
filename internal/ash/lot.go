package ash

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Repository struct{ DB *sql.DB }

func (r Repository) Create(ctx context.Context, batchID int64, kind string, kg float64) (int64, error) {
	if kg <= 0 {
		return 0, fmt.Errorf("ash quantity must be positive")
	}
	var id int64
	err := r.DB.QueryRowContext(ctx, `INSERT INTO ash_lots(batch_id,ash_type,kg,status) VALUES($1,$2,$3,'created') RETURNING id`, batchID, kind, kg).Scan(&id)
	return id, err
}
func (r Repository) UpdateStatus(ctx context.Context, id int64, from, to Status) error {
	result, err := r.DB.ExecContext(ctx, `UPDATE ash_lots SET status=$1 WHERE id=$2 AND status=$3`, to, id, from)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return fmt.Errorf("ash status conflict")
	}
	return nil
}
func (r Repository) StartRun(ctx context.Context, lotID int64, at time.Time) (int64, error) {
	var id int64
	err := r.DB.QueryRowContext(ctx, `INSERT INTO stabilization_runs(ash_lot_id,status,attempt,started_at) VALUES($1,'running',1,$2) RETURNING id`, lotID, at).Scan(&id)
	return id, err
}
func (r Repository) FinishRun(ctx context.Context, id int64, passed bool, reason string, at time.Time) error {
	status := "failed"
	if passed {
		status = "passed"
	}
	_, err := r.DB.ExecContext(ctx, `UPDATE stabilization_runs SET status=$1,finished_at=$2,failure_reason=$3 WHERE id=$4 AND status='running'`, status, at, reason, id)
	return err
}
