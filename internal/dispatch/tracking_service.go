package dispatch

import (
	"context"
	"time"
)

type TrackingService struct {
	Repository Repository
	Clock      func() time.Time
}

func (s TrackingService) Append(ctx context.Context, manifestID, version int64, next Checkpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.Repository.AppendCheckpoint(ctx, manifestID, version, next)
}

func (s TrackingService) History(ctx context.Context, manifestID int64) ([]Checkpoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.Repository.Checkpoints(ctx, manifestID)
}
