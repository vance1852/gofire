package intake

import (
	"context"
	"fmt"
	"time"
)

type CapacityRepository interface {
	OpenWindow(context.Context, OpenCapacityWindowInput, time.Time) (CapacityWindow, error)
	Schedule(context.Context, ScheduleCapacityInput, time.Time) (CapacityReservation, bool, error)
	Cancel(context.Context, CancelCapacityInput, time.Time) (CapacityReservation, bool, error)
	Reservation(context.Context, int64) (CapacityReservation, error)
	Window(context.Context, int64) (CapacityWindow, error)
}

type CapacityService struct {
	Repository CapacityRepository
	Clock      func() time.Time
}

func (s CapacityService) OpenWindow(ctx context.Context, in OpenCapacityWindowInput) (CapacityWindow, error) {
	if err := ctx.Err(); err != nil {
		return CapacityWindow{}, err
	}
	if s.Repository == nil {
		return CapacityWindow{}, ErrCapacityRepositoryUnavailable
	}
	now := s.now()
	normalized, err := normalizeOpenCapacityWindowInput(in, now)
	if err != nil {
		return CapacityWindow{}, err
	}
	window, err := s.Repository.OpenWindow(ctx, normalized, now)
	if err != nil {
		return CapacityWindow{}, fmt.Errorf("open intake capacity window: %w", err)
	}
	return window, nil
}

func (s CapacityService) Schedule(ctx context.Context, in ScheduleCapacityInput) (ScheduleCapacityResult, error) {
	if err := ctx.Err(); err != nil {
		return ScheduleCapacityResult{}, err
	}
	if s.Repository == nil {
		return ScheduleCapacityResult{}, ErrCapacityRepositoryUnavailable
	}
	normalized, err := normalizeScheduleCapacityInput(in)
	if err != nil {
		return ScheduleCapacityResult{}, err
	}
	reservation, replayed, err := s.Repository.Schedule(ctx, normalized, s.now())
	if err != nil {
		return ScheduleCapacityResult{}, fmt.Errorf("schedule intake reservation: %w", err)
	}
	return ScheduleCapacityResult{Reservation: reservation, Replayed: replayed}, nil
}

func (s CapacityService) Cancel(ctx context.Context, in CancelCapacityInput) (CancelCapacityResult, error) {
	if err := ctx.Err(); err != nil {
		return CancelCapacityResult{}, err
	}
	if s.Repository == nil {
		return CancelCapacityResult{}, ErrCapacityRepositoryUnavailable
	}
	normalized, err := normalizeCancelCapacityInput(in)
	if err != nil {
		return CancelCapacityResult{}, err
	}
	reservation, replayed, err := s.Repository.Cancel(ctx, normalized, s.now())
	if err != nil {
		return CancelCapacityResult{}, fmt.Errorf("cancel intake reservation: %w", err)
	}
	return CancelCapacityResult{Reservation: reservation, Replayed: replayed}, nil
}

func (s CapacityService) Reservation(ctx context.Context, id int64) (CapacityReservation, error) {
	if err := ctx.Err(); err != nil {
		return CapacityReservation{}, err
	}
	if s.Repository == nil {
		return CapacityReservation{}, ErrCapacityRepositoryUnavailable
	}
	if id <= 0 {
		return CapacityReservation{}, fmt.Errorf("%w: reservation is required", ErrCapacityInvalidInput)
	}
	reservation, err := s.Repository.Reservation(ctx, id)
	if err != nil {
		return CapacityReservation{}, fmt.Errorf("load intake reservation: %w", err)
	}
	return reservation, nil
}

func (s CapacityService) Window(ctx context.Context, id int64) (CapacityWindow, error) {
	if err := ctx.Err(); err != nil {
		return CapacityWindow{}, err
	}
	if s.Repository == nil {
		return CapacityWindow{}, ErrCapacityRepositoryUnavailable
	}
	if id <= 0 {
		return CapacityWindow{}, fmt.Errorf("%w: capacity window is required", ErrCapacityInvalidInput)
	}
	window, err := s.Repository.Window(ctx, id)
	if err != nil {
		return CapacityWindow{}, fmt.Errorf("load intake capacity window: %w", err)
	}
	return window, nil
}

func (s CapacityService) now() time.Time {
	if s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}
