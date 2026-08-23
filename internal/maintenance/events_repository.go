package maintenance

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

func (r Repository) Events(ctx context.Context, actor Actor, workOrderID int64) ([]Event, error) {
	if r.DB == nil {
		return nil, ErrRepositoryUnavailable
	}
	if err := verifyActor(ctx, r.DB, actor); err != nil {
		return nil, err
	}
	var exists bool
	if err := r.DB.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM maintenance_work_orders WHERE id=$1 AND plant_id=$2)`,
		workOrderID, actor.PlantID).Scan(&exists); err != nil {
		return nil, databaseError(ctx, "verify maintenance work order for events", err)
	}
	if !exists {
		return nil, fmt.Errorf("%w: %d", ErrWorkOrderNotFound, workOrderID)
	}
	rows, err := r.DB.QueryContext(ctx, `
		SELECT id,work_order_id,plant_id,from_status,to_status,owner_id,actor_id,
			request_id,action,details,occurred_at
		FROM maintenance_work_order_events
		WHERE work_order_id=$1 AND plant_id=$2
		ORDER BY occurred_at,id`, workOrderID, actor.PlantID)
	if err != nil {
		return nil, databaseError(ctx, "query maintenance events", err)
	}
	defer rows.Close()
	events := make([]Event, 0)
	for rows.Next() {
		var event Event
		var ownerID, actorID sql.NullInt64
		var details []byte
		if err = rows.Scan(
			&event.ID, &event.WorkOrderID, &event.PlantID, &event.From, &event.To,
			&ownerID, &actorID, &event.RequestID, &event.Action, &details, &event.At,
		); err != nil {
			return nil, databaseError(ctx, "scan maintenance event", err)
		}
		if ownerID.Valid {
			value := ownerID.Int64
			event.OwnerID = &value
		}
		if actorID.Valid {
			value := actorID.Int64
			event.ActorID = &value
		}
		if err = json.Unmarshal(details, &event.Details); err != nil {
			return nil, fmt.Errorf("decode maintenance event %d: %w", event.ID, err)
		}
		events = append(events, event)
	}
	if err = rows.Err(); err != nil {
		return nil, databaseError(ctx, "iterate maintenance events", err)
	}
	return events, nil
}
