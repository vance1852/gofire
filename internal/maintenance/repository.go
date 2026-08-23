package maintenance

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Repository struct{ DB *sql.DB }

func (r Repository) Create(ctx context.Context, plantID int64, asset string, priority Status, due *time.Time) (int64, error) {
	var id int64
	err := r.DB.QueryRowContext(ctx, `INSERT INTO maintenance_work_orders(plant_id,asset_code,priority,status,due_at) VALUES($1,$2,$3,'open',$4) RETURNING id`, plantID, asset, priority, due).Scan(&id)
	return id, err
}
func (r Repository) Assign(ctx context.Context, id, version, owner int64) error {
	result, err := r.DB.ExecContext(ctx, `UPDATE maintenance_work_orders SET owner_id=$1,status='assigned',version=version+1 WHERE id=$2 AND version=$3 AND status='open'`, owner, id, version)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return fmt.Errorf("work order assignment conflict")
	}
	return nil
}
func (r Repository) Due(ctx context.Context, now time.Time) ([]int64, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT id FROM maintenance_work_orders WHERE status NOT IN ('completed','cancelled') AND due_at IS NOT NULL AND due_at <= $1 ORDER BY due_at,id`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
