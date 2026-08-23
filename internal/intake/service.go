package intake

import (
	"context"
	"fmt"
	"time"
)

type IntakeService struct {
	Contracts map[int64]Contract
	Slots     []Slot
	Clock     func() time.Time
}

func (s *IntakeService) Schedule(ctx context.Context, contractID int64, in DeliveryInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	contract, ok := s.Contracts[contractID]
	if !ok {
		return fmt.Errorf("contract not found")
	}
	if err := contract.Accepts(in); err != nil {
		return err
	}
	when := in.ArrivalWindowStart
	if s.Clock != nil {
		when = s.Clock()
	}
	slots, err := Reserve(s.Slots, when, in.DeclaredKG)
	if err != nil {
		return err
	}
	s.Slots = slots
	return nil
}
func (s *IntakeService) Cancel(ctx context.Context, when time.Time, kg float64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.Slots = Release(s.Slots, when, kg)
	return nil
}
func (s IntakeService) Capacity(at time.Time) float64 {
	total := 0.0
	for _, slot := range s.Slots {
		if !at.Before(slot.Start) && at.Before(slot.End) {
			total += slot.Remaining()
		}
	}
	return total
}
func (s IntakeService) ValidateSlots() error {
	for _, slot := range s.Slots {
		if err := slot.Validate(); err != nil {
			return err
		}
	}
	return nil
}
