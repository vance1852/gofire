package audit

import (
	"context"
	"database/sql"
	"time"
)

type Record struct {
	ID int64
	Event
	CreatedAt time.Time
}
type Query struct{ DB *sql.DB }

func (q Query) ForObject(ctx context.Context, typ, id string) ([]Record, error) {
	rows, err := q.DB.QueryContext(ctx, `SELECT id,request_id,actor_id,object_type,object_id,action,result,details,created_at FROM audit_events WHERE object_type=$1 AND object_id=$2 ORDER BY created_at,id`, typ, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		var r Record
		var details []byte
		if err := rows.Scan(&r.ID, &r.RequestID, &r.ActorID, &r.ObjectType, &r.ObjectID, &r.Action, &r.Result, &details, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.Details = map[string]any{"raw": string(details)}
		out = append(out, r)
	}
	return out, rows.Err()
}
