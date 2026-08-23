package burn

import (
	"context"
	"fmt"
	"time"
)

type BatchService struct {
	Repository interface {
		Transition(context.Context, int64, int64, Status, time.Time, Event) error
	}
	Clock func() time.Time
}

func (s BatchService) Move(ctx context.Context, b Batch, next Status, actor *int64) (Batch, error) {
	if err := ctx.Err(); err != nil {
		return b, err
	}
	at := s.now()
	updated, err := Advance(b, next, at)
	if err != nil {
		return b, err
	}
	if s.Repository != nil {
		if err = s.Repository.Transition(ctx, b.ID, b.Version, next, at, Event{Type: string(next), Payload: []byte(`{}`), At: at, ActorID: actor}); err != nil {
			return b, fmt.Errorf("persist batch transition: %w", err)
		}
	}
	return updated, nil
}
func (s BatchService) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}
func (s BatchService) Abort(ctx context.Context, b Batch, actor *int64) (Batch, error) {
	return s.Move(ctx, b, Aborted, actor)
}
func (s BatchService) Complete(ctx context.Context, b Batch, actor *int64) (Batch, error) {
	return s.Move(ctx, b, Completed, actor)
}
