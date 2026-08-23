package dispatch

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Repository struct{ DB *sql.DB }

func (r Repository) Create(ctx context.Context, plantID, lotID int64, no, destination string) (int64, error) {
	var id int64
	err := r.DB.QueryRowContext(ctx, `INSERT INTO manifests(plant_id,ash_lot_id,manifest_no,destination,status) VALUES($1,$2,$3,$4,'draft') RETURNING id`, plantID, lotID, no, destination).Scan(&id)
	return id, err
}
func (r Repository) Move(ctx context.Context, id, version int64, from, to Status, at time.Time) error {
	result, err := r.DB.ExecContext(ctx, `UPDATE manifests SET status=$1,version=version+1,sealed_at=CASE WHEN $1='sealed' THEN $2 ELSE sealed_at END,delivered_at=CASE WHEN $1='delivered' THEN $2 ELSE delivered_at END WHERE id=$3 AND version=$4 AND status=$5`, to, at, id, version, from)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return fmt.Errorf("manifest version or state conflict")
	}
	return nil
}
