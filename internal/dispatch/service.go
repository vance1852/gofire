package dispatch

import (
	"context"
	"fmt"
	"time"
)

type DispatchService struct{ Clock func() time.Time }

func (s DispatchService) Seal(ctx context.Context, m Manifest) (Manifest, error) {
	if err := ctx.Err(); err != nil {
		return m, err
	}
	return Seal(m)
}
func (s DispatchService) Send(ctx context.Context, m Manifest) (Manifest, error) {
	if err := ctx.Err(); err != nil {
		return m, err
	}
	return Dispatch(m)
}
func (s DispatchService) Receive(ctx context.Context, m Manifest) (Manifest, error) {
	if err := ctx.Err(); err != nil {
		return m, err
	}
	return Deliver(m)
}
func (s DispatchService) AddCheckpoint(ctx context.Context, chain []Checkpoint, next Checkpoint) ([]Checkpoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return AppendCheckpoint(chain, next)
}
func (s DispatchService) Validate(m Manifest) error {
	if m.ID <= 0 {
		return fmt.Errorf("manifest id is required")
	}
	if m.Version < 1 {
		return fmt.Errorf("manifest version is invalid")
	}
	return nil
}
func (s DispatchService) Now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}
