package burn

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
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
	if next == Completed || next == Aborted {
		return fmt.Errorf("transition burn batch to %s: %w", next, ErrLifecycleCommandRequired)
	}
	if at.IsZero() || strings.TrimSpace(event.Type) == "" || event.At.IsZero() || len(event.Payload) == 0 || !json.Valid(event.Payload) {
		return fmt.Errorf("transition burn batch: transition time and complete event fields are required")
	}
	tx, err := r.beginLifecycleTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	batch, err := lockBatch(ctx, tx, id)
	if err != nil {
		return fmt.Errorf("transition burn batch: %w", err)
	}
	var actorID int64
	if event.ActorID != nil {
		actorID = *event.ActorID
	}
	if err = requireActorForBatch(ctx, tx, batch.PlantID, actorID); err != nil {
		return fmt.Errorf("transition burn batch: %w", err)
	}
	if err = requireBatchVersion(batch.Batch, version); err != nil {
		return fmt.Errorf("transition burn batch: %w", err)
	}
	if _, err = Advance(batch.Batch, next, at); err != nil {
		return fmt.Errorf("transition burn batch: %w: %v", ErrBatchStateConflict, err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE incineration_batches
		SET status=$1,version=version+1,
			started_at=CASE WHEN $1='burning' THEN $2 ELSE started_at END
		WHERE id=$3 AND version=$4 AND status=$5`, next, at, id, version, batch.Status)
	if err != nil {
		return fmt.Errorf("persist burn batch transition: %w", err)
	}
	if err = requireOneRow(result, ErrBatchVersionConflict); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO burn_events(batch_id,event_type,payload,occurred_at,actor_id) VALUES($1,$2,$3,$4,$5)`, id, event.Type, event.Payload, event.At, event.ActorID); err != nil {
		return fmt.Errorf("insert burn transition event: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit burn batch transition: %w", err)
	}
	return nil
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
