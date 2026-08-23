package audit

import (
	"context"
	"database/sql"
	"encoding/json"
)

type Event struct {
	RequestID, ObjectType, ObjectID, Action, Result string
	ActorID                                         *int64
	Details                                         map[string]any
}
type Repository struct{ DB *sql.DB }

func (r Repository) Append(ctx context.Context, e Event) error {
	payload, _ := json.Marshal(e.Details)
	_, err := r.DB.ExecContext(ctx, `INSERT INTO audit_events(request_id,actor_id,object_type,object_id,action,result,details) VALUES($1,$2,$3,$4,$5,$6,$7)`, e.RequestID, e.ActorID, e.ObjectType, e.ObjectID, e.Action, e.Result, payload)
	return err
}
