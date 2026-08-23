package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

type Event struct {
	RequestID, ObjectType, ObjectID, Action, Result string
	ActorID                                         *int64
	Details                                         map[string]any
}
type Repository struct{ DB *sql.DB }

func (r Repository) Append(ctx context.Context, e Event) error {
	if r.DB == nil {
		return fmt.Errorf("audit database is nil")
	}
	return appendEvent(ctx, r.DB, e)
}

// AppendTx persists an audit event through the caller's transaction. Keeping
// this operation on the repository makes it possible for a service to commit
// business rows and their audit trail as one PostgreSQL unit.
func (r Repository) AppendTx(ctx context.Context, tx *sql.Tx, e Event) error {
	if tx == nil {
		return fmt.Errorf("audit transaction is nil")
	}
	return appendEvent(ctx, tx, e)
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func appendEvent(ctx context.Context, db execer, e Event) error {
	payload, err := json.Marshal(e.Details)
	if err != nil {
		return fmt.Errorf("marshal audit details: %w", err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO audit_events(request_id,actor_id,object_type,object_id,action,result,details) VALUES($1,$2,$3,$4,$5,$6,$7)`, e.RequestID, e.ActorID, e.ObjectType, e.ObjectID, e.Action, e.Result, payload)
	return err
}
