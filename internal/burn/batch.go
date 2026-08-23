package burn

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Event struct {
	Type    string
	Payload []byte
	At      time.Time
	ActorID *int64
}
type Repository struct{ DB *sql.DB }

func (r Repository) Create(ctx context.Context, plantID, deliveryID int64, furnace string) (int64, error) {
	var id int64
	err := r.DB.QueryRowContext(ctx, `INSERT INTO incineration_batches(plant_id,delivery_id,furnace_no,status) VALUES($1,$2,$3,'queued') RETURNING id`, plantID, deliveryID, furnace).Scan(&id)
	return id, err
}
func (r Repository) Transition(ctx context.Context, id, version int64, next Status, at time.Time, event Event) error {
	if next == Completed {
		_, err := r.CompleteSafely(ctx, id, version, event.ActorID, at)
		return err
	}
	if next == Aborted {
		_, _, err := r.AbortWithRecovery(ctx, id, version, event.ActorID, "batch transition requested safety shutdown", at)
		return err
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE incineration_batches SET status=$1,version=version+1,started_at=CASE WHEN $1='burning' THEN $2 ELSE started_at END,completed_at=CASE WHEN $1='completed' THEN $2 ELSE completed_at END WHERE id=$3 AND version=$4`, next, at, id, version)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return fmt.Errorf("batch version conflict")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO burn_events(batch_id,event_type,payload,occurred_at,actor_id) VALUES($1,$2,$3,$4,$5)`, id, event.Type, event.Payload, event.At, event.ActorID); err != nil {
		return err
	}
	return tx.Commit()
}
func (r Repository) Events(ctx context.Context, id int64) ([]Event, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT event_type,payload,occurred_at,actor_id FROM burn_events WHERE batch_id=$1 ORDER BY occurred_at,id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.Type, &e.Payload, &e.At, &e.ActorID); err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}
