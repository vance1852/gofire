package audit

import (
	"context"
	"database/sql"
	"fmt"
)

type Service struct{ Repository Repository }

func (s Service) Record(ctx context.Context, e Event) error {
	if err := validateEvent(ctx, e); err != nil {
		return err
	}
	return s.Repository.Append(ctx, e)
}

// RecordTx applies the same event validation as Record and writes through the
// supplied transaction, so callers can keep the audit row atomic with their
// domain updates.
func (s Service) RecordTx(ctx context.Context, tx *sql.Tx, e Event) error {
	if err := validateEvent(ctx, e); err != nil {
		return err
	}
	return s.Repository.AppendTx(ctx, tx, e)
}
func (s Service) Success(ctx context.Context, requestID, typ, id, action string, actor *int64, details map[string]any) error {
	return s.Record(ctx, Event{RequestID: requestID, ObjectType: typ, ObjectID: id, Action: action, Result: "success", ActorID: actor, Details: details})
}
func (s Service) Failure(ctx context.Context, requestID, typ, id, action string, actor *int64, details map[string]any) error {
	return s.Record(ctx, Event{RequestID: requestID, ObjectType: typ, ObjectID: id, Action: action, Result: "failure", ActorID: actor, Details: details})
}

func (s Service) SuccessTx(ctx context.Context, tx *sql.Tx, requestID, typ, id, action string, actor *int64, details map[string]any) error {
	return s.RecordTx(ctx, tx, Event{RequestID: requestID, ObjectType: typ, ObjectID: id, Action: action, Result: "success", ActorID: actor, Details: details})
}

func (s Service) FailureTx(ctx context.Context, tx *sql.Tx, requestID, typ, id, action string, actor *int64, details map[string]any) error {
	return s.RecordTx(ctx, tx, Event{RequestID: requestID, ObjectType: typ, ObjectID: id, Action: action, Result: "failure", ActorID: actor, Details: details})
}

func validateEvent(ctx context.Context, e Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.RequestID == "" || e.ObjectType == "" || e.ObjectID == "" || e.Action == "" {
		return fmt.Errorf("audit event is incomplete")
	}
	return nil
}
