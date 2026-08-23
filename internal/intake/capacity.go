package intake

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

var (
	ErrCapacityInvalidInput          = errors.New("invalid intake capacity input")
	ErrCapacityRepositoryUnavailable = errors.New("intake capacity repository unavailable")
	ErrCapacityWindowNotFound        = errors.New("intake capacity window not found")
	ErrCapacityWindowConflict        = errors.New("intake capacity window conflict")
	ErrCapacityWindowClosed          = errors.New("intake capacity window is closed")
	ErrCapacityExceeded              = errors.New("intake capacity exceeded")
	ErrCapacityOwnerNotFound         = errors.New("intake reservation owner not found")
	ErrCapacityOwnerNotEligible      = errors.New("intake reservation owner is not eligible")
	ErrCapacityContractNotFound      = errors.New("waste contract not found")
	ErrCapacityContractNotEligible   = errors.New("waste contract is not eligible")
	ErrCapacityReservationNotFound   = errors.New("intake reservation not found")
	ErrCapacityReservationConflict   = errors.New("intake reservation conflicts with an active booking")
	ErrCapacityReservationOwner      = errors.New("intake reservation ownership mismatch")
	ErrCapacityReservationVersion    = errors.New("intake reservation version conflict")
	ErrCapacityReservationState      = errors.New("intake reservation state conflict")
	ErrScheduleIdempotencyConflict   = errors.New("schedule idempotency key conflict")
	ErrCancelIdempotencyConflict     = errors.New("cancel idempotency key conflict")
	ErrCapacityInvariant             = errors.New("intake capacity invariant violation")
)

type CapacityWindowStatus string

const (
	CapacityWindowOpen   CapacityWindowStatus = "open"
	CapacityWindowClosed CapacityWindowStatus = "closed"
)

type CapacityReservationStatus string

const (
	CapacityReserved  CapacityReservationStatus = "reserved"
	CapacityCancelled CapacityReservationStatus = "cancelled"
)

type CapacityWindow struct {
	ID         int64
	PlantID    int64
	CreatedBy  int64
	StartsAt   time.Time
	EndsAt     time.Time
	CapacityKG float64
	ReservedKG float64
	Status     CapacityWindowStatus
	Version    int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (w CapacityWindow) RemainingKG() float64 {
	return w.CapacityKG - w.ReservedKG
}

type CapacityReservation struct {
	ID                    int64
	WindowID              int64
	ContractID            int64
	OwnerID               int64
	RequestKey            string
	ExternalRef           string
	ReservedKG            float64
	Status                CapacityReservationStatus
	Version               int64
	CancelledBy           *int64
	CancelRequestKey      *string
	CancelExpectedVersion *int64
	CreatedAt             time.Time
	UpdatedAt             time.Time
	CancelledAt           *time.Time
}

type OpenCapacityWindowInput struct {
	PlantID    int64
	CreatedBy  int64
	StartsAt   time.Time
	EndsAt     time.Time
	CapacityKG float64
}

type ScheduleCapacityInput struct {
	WindowID    int64
	ContractID  int64
	OwnerID     int64
	RequestKey  string
	ExternalRef string
	Kilograms   float64
}

type CancelCapacityInput struct {
	ReservationID   int64
	OwnerID         int64
	ExpectedVersion int64
	RequestKey      string
}

type ScheduleCapacityResult struct {
	Reservation CapacityReservation
	Replayed    bool
}

type CancelCapacityResult struct {
	Reservation CapacityReservation
	Replayed    bool
}

func normalizeOpenCapacityWindowInput(in OpenCapacityWindowInput, now time.Time) (OpenCapacityWindowInput, error) {
	if in.PlantID <= 0 || in.CreatedBy <= 0 {
		return in, fmt.Errorf("%w: plant and creator are required", ErrCapacityInvalidInput)
	}
	if in.StartsAt.IsZero() || in.EndsAt.IsZero() || !in.EndsAt.After(in.StartsAt) {
		return in, fmt.Errorf("%w: capacity window times are invalid", ErrCapacityInvalidInput)
	}
	if !in.EndsAt.After(now) {
		return in, fmt.Errorf("%w: capacity window must end in the future", ErrCapacityInvalidInput)
	}
	kg, err := normalizeCapacityKilograms(in.CapacityKG)
	if err != nil {
		return in, err
	}
	in.CapacityKG = kg
	return in, nil
}

func normalizeScheduleCapacityInput(in ScheduleCapacityInput) (ScheduleCapacityInput, error) {
	if in.WindowID <= 0 || in.ContractID <= 0 || in.OwnerID <= 0 {
		return in, fmt.Errorf("%w: window, contract, and owner are required", ErrCapacityInvalidInput)
	}
	in.RequestKey = strings.TrimSpace(in.RequestKey)
	in.ExternalRef = strings.TrimSpace(in.ExternalRef)
	if in.RequestKey == "" || len(in.RequestKey) > 200 {
		return in, fmt.Errorf("%w: request key is invalid", ErrCapacityInvalidInput)
	}
	if in.ExternalRef == "" || len(in.ExternalRef) > 200 {
		return in, fmt.Errorf("%w: external reference is invalid", ErrCapacityInvalidInput)
	}
	kg, err := normalizeCapacityKilograms(in.Kilograms)
	if err != nil {
		return in, err
	}
	in.Kilograms = kg
	return in, nil
}

func normalizeCancelCapacityInput(in CancelCapacityInput) (CancelCapacityInput, error) {
	if in.ReservationID <= 0 || in.OwnerID <= 0 || in.ExpectedVersion <= 0 {
		return in, fmt.Errorf("%w: reservation, owner, and version are required", ErrCapacityInvalidInput)
	}
	in.RequestKey = strings.TrimSpace(in.RequestKey)
	if in.RequestKey == "" || len(in.RequestKey) > 200 {
		return in, fmt.Errorf("%w: cancellation request key is invalid", ErrCapacityInvalidInput)
	}
	return in, nil
}

func normalizeCapacityKilograms(value float64) (float64, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 || value > 1_000_000_000 {
		return 0, fmt.Errorf("%w: kilograms must be finite and positive", ErrCapacityInvalidInput)
	}
	rounded := math.Round(value*1000) / 1000
	if math.Abs(value-rounded) > 0.000000001 {
		return 0, fmt.Errorf("%w: kilograms support at most three decimal places", ErrCapacityInvalidInput)
	}
	return rounded, nil
}
