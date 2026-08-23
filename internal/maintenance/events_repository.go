package maintenance

import (
	"context"
	"fmt"
	"time"
)

func (r Repository) AssignWithEvent(ctx context.Context, id, version, owner int64, at time.Time) error {
	return r.transition(ctx, id, version, owner, Open, Assigned, at, false)
}

func (r Repository) MoveOwned(ctx context.Context, id, version, owner int64, from, to Status, at time.Time) error {
	return r.transition(ctx, id, version, owner, from, to, at, true)
}

func (r Repository) transition(ctx context.Context, id, version, owner int64, from, to Status, at time.Time, requireOwner bool) error {
	if owner <= 0 || at.IsZero() {
		return fmt.Errorf("maintenance transition identity is required")
	}
	if !map[Status]map[Status]bool{Open: {Assigned: true}, Assigned: {InProgress: true, Blocked: true, Cancelled: true}, InProgress: {Blocked: true, Completed: true, Cancelled: true}, Blocked: {InProgress: true, Cancelled: true}}[from][to] {
		return fmt.Errorf("invalid maintenance transition")
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var query string
	var args []any
	if requireOwner {
		query = `UPDATE maintenance_work_orders SET status=$1,version=version+1 WHERE id=$2 AND version=$3 AND status=$4 AND owner_id=$5`
		args = []any{to, id, version, from, owner}
	} else {
		query = `UPDATE maintenance_work_orders SET owner_id=$1,status=$2,version=version+1 WHERE id=$3 AND version=$4 AND status=$5`
		args = []any{owner, to, id, version, from}
	}
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("work order transition conflict")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO maintenance_work_order_events(work_order_id,from_status,to_status,owner_id,occurred_at) VALUES($1,$2,$3,$4,$5)`, id, from, to, owner, at); err != nil {
		return err
	}
	return tx.Commit()
}

type Event struct {
	From, To Status
	OwnerID  int64
	At       time.Time
}

func (r Repository) Events(ctx context.Context, id int64) ([]Event, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT from_status,to_status,COALESCE(owner_id,0),occurred_at FROM maintenance_work_order_events WHERE work_order_id=$1 ORDER BY occurred_at,id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.From, &e.To, &e.OwnerID, &e.At); err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}
