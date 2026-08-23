package maintenance

import (
	"context"
	"time"
)

type Service struct {
	Repository Repository
	Clock      func() time.Time
}

func (s Service) Assign(ctx context.Context, id, version, owner int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.Repository.AssignWithEvent(ctx, id, version, owner, s.now())
}

func (s Service) Move(ctx context.Context, id, version, owner int64, from, to Status) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.Repository.MoveOwned(ctx, id, version, owner, from, to, s.now())
}

func (s Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}
