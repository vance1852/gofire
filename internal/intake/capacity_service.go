package intake

import (
	"context"
	"fmt"
)

type CapacityRepository interface {
	OpenWindow(context.Context, Actor, OpenCapacityWindowInput) (CapacityWindow, error)
	Schedule(context.Context, Actor, ScheduleCapacityInput) (CapacityReservation, bool, error)
	Cancel(context.Context, Actor, CancelCapacityInput) (CapacityReservation, bool, error)
	Reservation(context.Context, Actor, int64) (CapacityReservation, error)
	Window(context.Context, Actor, int64) (CapacityWindow, error)
}

type CapacityService struct {
	Repository CapacityRepository
}

func (s CapacityService) OpenWindow(ctx context.Context, actor Actor, in OpenCapacityWindowInput) (CapacityWindow, error) {
	if err := ctx.Err(); err != nil {
		return CapacityWindow{}, err
	}
	if err := actor.validate(CapacityRoleCompliance, CapacityRoleAdmin); err != nil {
		return CapacityWindow{}, err
	}
	if s.Repository == nil {
		return CapacityWindow{}, ErrCapacityRepositoryUnavailable
	}
	normalized, err := normalizeOpenCapacityWindowInput(in)
	if err != nil {
		return CapacityWindow{}, err
	}
	window, err := s.Repository.OpenWindow(ctx, actor, normalized)
	if err != nil {
		return CapacityWindow{}, fmt.Errorf("open intake capacity window: %w", err)
	}
	return window, nil
}

func (s CapacityService) Schedule(ctx context.Context, actor Actor, in ScheduleCapacityInput) (ScheduleCapacityResult, error) {
	if err := ctx.Err(); err != nil {
		return ScheduleCapacityResult{}, err
	}
	if err := actor.validate(CapacityRoleOperator, CapacityRoleCompliance, CapacityRoleAdmin); err != nil {
		return ScheduleCapacityResult{}, err
	}
	if s.Repository == nil {
		return ScheduleCapacityResult{}, ErrCapacityRepositoryUnavailable
	}
	normalized, err := normalizeScheduleCapacityInput(in)
	if err != nil {
		return ScheduleCapacityResult{}, err
	}
	reservation, replayed, err := s.Repository.Schedule(ctx, actor, normalized)
	if err != nil {
		return ScheduleCapacityResult{}, fmt.Errorf("schedule intake reservation: %w", err)
	}
	return ScheduleCapacityResult{Reservation: reservation, Replayed: replayed}, nil
}

func (s CapacityService) Cancel(ctx context.Context, actor Actor, in CancelCapacityInput) (CancelCapacityResult, error) {
	if err := ctx.Err(); err != nil {
		return CancelCapacityResult{}, err
	}
	if err := actor.validate(CapacityRoleOperator, CapacityRoleCompliance, CapacityRoleAdmin); err != nil {
		return CancelCapacityResult{}, err
	}
	if s.Repository == nil {
		return CancelCapacityResult{}, ErrCapacityRepositoryUnavailable
	}
	normalized, err := normalizeCancelCapacityInput(in)
	if err != nil {
		return CancelCapacityResult{}, err
	}
	if actor.Role == CapacityRoleOperator {
		if canceller, ok := s.Repository.(interface {
			CancelScheduledDelivery(context.Context, Actor, int64) error
		}); ok {
			if err := canceller.CancelScheduledDelivery(ctx, actor, normalized.ReservationID); err != nil {
				return CancelCapacityResult{}, fmt.Errorf("cancel scheduled intake delivery: %w", err)
			}
		}
	}
	reservation, replayed, err := s.Repository.Cancel(ctx, actor, normalized)
	if err != nil {
		return CancelCapacityResult{}, fmt.Errorf("cancel intake reservation: %w", err)
	}
	return CancelCapacityResult{Reservation: reservation, Replayed: replayed}, nil
}

func (s CapacityService) Reservation(ctx context.Context, actor Actor, id int64) (CapacityReservation, error) {
	if err := ctx.Err(); err != nil {
		return CapacityReservation{}, err
	}
	if err := actor.validate(CapacityRoleOperator, CapacityRoleCompliance, CapacityRoleAdmin); err != nil {
		return CapacityReservation{}, err
	}
	if s.Repository == nil {
		return CapacityReservation{}, ErrCapacityRepositoryUnavailable
	}
	if id <= 0 {
		return CapacityReservation{}, fmt.Errorf("%w: reservation is required", ErrCapacityInvalidInput)
	}
	reservation, err := s.Repository.Reservation(ctx, actor, id)
	if err != nil {
		return CapacityReservation{}, fmt.Errorf("load intake reservation: %w", err)
	}
	return reservation, nil
}

func (s CapacityService) Window(ctx context.Context, actor Actor, id int64) (CapacityWindow, error) {
	if err := ctx.Err(); err != nil {
		return CapacityWindow{}, err
	}
	if err := actor.validate(CapacityRoleOperator, CapacityRoleCompliance, CapacityRoleAdmin); err != nil {
		return CapacityWindow{}, err
	}
	if s.Repository == nil {
		return CapacityWindow{}, ErrCapacityRepositoryUnavailable
	}
	if id <= 0 {
		return CapacityWindow{}, fmt.Errorf("%w: capacity window is required", ErrCapacityInvalidInput)
	}
	window, err := s.Repository.Window(ctx, actor, id)
	if err != nil {
		return CapacityWindow{}, fmt.Errorf("load intake capacity window: %w", err)
	}
	return window, nil
}
