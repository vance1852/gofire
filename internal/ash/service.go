package ash

import (
	"context"
	"fmt"
	"time"
)

type StabilizationService struct{ Clock func() time.Time }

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
	now := time.Now()
	if s.Clock != nil {
		now = s.Clock()
	}
	return Certificate{LotID: lot.ID, Destination: destination, Permit: permit, IssuedAt: now, ValidUntil: now.Add(24 * time.Hour)}, nil
}
