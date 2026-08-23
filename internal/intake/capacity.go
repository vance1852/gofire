package intake

import (
	"errors"
	"fmt"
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
	ErrContractDailyCapacityExceeded = errors.New("waste contract daily capacity exceeded")
	ErrCapacityActorNotFound         = errors.New("intake actor not found")
	ErrCapacityActorNotEligible      = errors.New("intake actor is not eligible")
	ErrCapacityContractNotFound      = errors.New("waste contract not found")
	ErrCapacityContractNotEligible   = errors.New("waste contract is not eligible")
	ErrCapacityReservationNotFound   = errors.New("intake reservation not found")
	ErrCapacityReservationConflict   = errors.New("intake reservation conflicts with an existing delivery")
	ErrCapacityReservationOwner      = errors.New("intake reservation ownership mismatch")
	ErrCapacityReservationVersion    = errors.New("intake reservation version conflict")
	ErrCapacityReservationState      = errors.New("intake reservation state conflict")
	ErrCapacityDeliveryState         = errors.New("scheduled delivery can no longer be cancelled")
	ErrScheduleIdempotencyConflict   = errors.New("schedule idempotency key conflict")
	ErrCancelIdempotencyConflict     = errors.New("cancel idempotency key conflict")
	ErrCapacityInvariant             = errors.New("intake capacity invariant violation")
)

type CapacityRole string

const (
	CapacityRoleOperator   CapacityRole = "operator"
	CapacityRoleCompliance CapacityRole = "compliance"
	CapacityRoleAdmin      CapacityRole = "admin"
)

// Actor is supplied by the authenticated transport boundary. Mutation inputs
// deliberately carry no user, role, or plant fields of their own.
type Actor struct {
	UserID  int64
	PlantID int64
	Role    CapacityRole
}

func (a Actor) validate(allowed ...CapacityRole) error {
	if a.UserID <= 0 || a.PlantID <= 0 {
		return fmt.Errorf("%w: actor identity is required", ErrCapacityInvalidInput)
	}
	for _, role := range allowed {
		if a.Role == role {
			return nil
		}
	}
	return fmt.Errorf("%w: role=%q", ErrCapacityActorNotEligible, a.Role)
}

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
	ID              int64
	PlantID         int64
	CreatedBy       int64
	StartsAt        time.Time
	EndsAt          time.Time
	ServiceDate     time.Time
	ServiceTimezone string
	CapacityGrams   int64
	ReservedGrams   int64
	Status          CapacityWindowStatus
	Version         int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (w CapacityWindow) RemainingGrams() int64 {
	return w.CapacityGrams - w.ReservedGrams
}

type CapacityReservation struct {
	ID                    int64
	PlantID               int64
	WindowID              int64
	ContractID            int64
	DeliveryID            int64
	OwnerID               int64
	ServiceDate           time.Time
	RequestKey            string
	ExternalRef           string
	ReservedGrams         int64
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
	RequestID     string
	StartsAt      time.Time
	EndsAt        time.Time
	CapacityGrams int64
}

type ScheduleCapacityInput struct {
	RequestID   string
	WindowID    int64
	ContractID  int64
	RequestKey  string
	ExternalRef string
	Grams       int64
}

type CancelCapacityInput struct {
	RequestID       string
	ReservationID   int64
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

func normalizeOpenCapacityWindowInput(in OpenCapacityWindowInput) (OpenCapacityWindowInput, error) {
	var err error
	if in.RequestID, err = normalizeCapacityIdentifier("request ID", in.RequestID); err != nil {
		return in, err
	}
	if in.StartsAt.IsZero() || in.EndsAt.IsZero() || !in.EndsAt.After(in.StartsAt) {
		return in, fmt.Errorf("%w: capacity window times are invalid", ErrCapacityInvalidInput)
	}
	if err := validateCapacityGrams(in.CapacityGrams); err != nil {
		return in, err
	}
	return in, nil
}

func normalizeScheduleCapacityInput(in ScheduleCapacityInput) (ScheduleCapacityInput, error) {
	if in.WindowID <= 0 || in.ContractID <= 0 {
		return in, fmt.Errorf("%w: window and contract are required", ErrCapacityInvalidInput)
	}
	var err error
	if in.RequestID, err = normalizeCapacityIdentifier("request ID", in.RequestID); err != nil {
		return in, err
	}
	if in.RequestKey, err = normalizeCapacityIdentifier("request key", in.RequestKey); err != nil {
		return in, err
	}
	if in.ExternalRef, err = normalizeCapacityIdentifier("external reference", in.ExternalRef); err != nil {
		return in, err
	}
	if err := validateCapacityGrams(in.Grams); err != nil {
		return in, err
	}
	return in, nil
}

func normalizeCancelCapacityInput(in CancelCapacityInput) (CancelCapacityInput, error) {
	if in.ReservationID <= 0 || in.ExpectedVersion <= 0 {
		return in, fmt.Errorf("%w: reservation and version are required", ErrCapacityInvalidInput)
	}
	var err error
	if in.RequestID, err = normalizeCapacityIdentifier("request ID", in.RequestID); err != nil {
		return in, err
	}
	if in.RequestKey, err = normalizeCapacityIdentifier("cancellation request key", in.RequestKey); err != nil {
		return in, err
	}
	return in, nil
}

func normalizeCapacityIdentifier(name, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 200 {
		return "", fmt.Errorf("%w: %s is invalid", ErrCapacityInvalidInput, name)
	}
	return value, nil
}

func validateCapacityGrams(value int64) error {
	if value <= 0 || value > 100_000_000_000_000 {
		return fmt.Errorf("%w: grams must be positive and within the supported range", ErrCapacityInvalidInput)
	}
	return nil
}
