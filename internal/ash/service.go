package ash

import (
	"context"
	"fmt"
	"time"
)

type StabilizationService struct {
	Clock func() time.Time
	Store *Repository
}

func (s StabilizationService) Queue(ctx context.Context, lotID int64) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if s.Store == nil {
		return 0, fmt.Errorf("ash repository is required")
	}
	return s.Store.QueueStabilization(ctx, lotID, s.now())
}

func (s StabilizationService) Begin(ctx context.Context, lot Lot) (Lot, error) {
	if err := ctx.Err(); err != nil {
		return lot, err
	}
	return Start(lot)
}
func (s StabilizationService) Complete(ctx context.Context, lot Lot, passed bool) (Lot, error) {
	if err := ctx.Err(); err != nil {
		return lot, err
	}
	return Release(lot, passed)
}
func (s StabilizationService) Certificate(ctx context.Context, lot Lot, destination, permit string) (Certificate, error) {
	if err := ctx.Err(); err != nil {
		return Certificate{}, err
	}
	if lot.Status != Released {
		return Certificate{}, fmt.Errorf("lot is not released")
	}
	now := s.now()
	return Certificate{LotID: lot.ID, Destination: destination, Permit: permit, IssuedAt: now, ValidUntil: now.Add(24 * time.Hour)}, nil
}

func (s StabilizationService) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}
