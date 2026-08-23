package audit

import (
	"context"
	"fmt"
)

type Service struct{ Repository Repository }

func (s Service) Record(ctx context.Context, e Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.RequestID == "" || e.ObjectType == "" || e.ObjectID == "" || e.Action == "" {
		return fmt.Errorf("audit event is incomplete")
	}
	return s.Repository.Append(ctx, e)
}
func (s Service) Success(ctx context.Context, requestID, typ, id, action string, actor *int64, details map[string]any) error {
	return s.Record(ctx, Event{RequestID: requestID, ObjectType: typ, ObjectID: id, Action: action, Result: "success", ActorID: actor, Details: details})
}
func (s Service) Failure(ctx context.Context, requestID, typ, id, action string, actor *int64, details map[string]any) error {
	return s.Record(ctx, Event{RequestID: requestID, ObjectType: typ, ObjectID: id, Action: action, Result: "failure", ActorID: actor, Details: details})
}
