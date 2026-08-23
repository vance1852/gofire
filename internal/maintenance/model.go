package maintenance

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrInvalidInput          = errors.New("invalid maintenance input")
	ErrActorForbidden        = errors.New("maintenance actor is not permitted")
	ErrActorNotFound         = errors.New("maintenance actor was not found")
	ErrWorkOrderNotFound     = errors.New("maintenance work order was not found")
	ErrWorkOrderVersion      = errors.New("maintenance work order version conflict")
	ErrWorkOrderState        = errors.New("maintenance work order state conflict")
	ErrAssetNotFound         = errors.New("maintenance asset was not found")
	ErrAssetInactive         = errors.New("maintenance asset is inactive")
	ErrTechnicianUnavailable = errors.New("maintenance technician is unavailable")
	ErrOwnerMismatch         = errors.New("maintenance work order owner mismatch")
	ErrPartStockVersion      = errors.New("maintenance part stock version conflict")
	ErrPartsUnavailable      = errors.New("maintenance parts are unavailable")
	ErrChecksIncomplete      = errors.New("maintenance checks are incomplete")
	ErrCheckNotFound         = errors.New("maintenance check was not found")
	ErrLeaseLost             = errors.New("maintenance escalation lease lost")
	ErrRepositoryUnavailable = errors.New("maintenance repository is unavailable")
)

type ActorRole string

const (
	RoleMaintenance ActorRole = "maintenance"
	RoleAdmin       ActorRole = "admin"
)

type Actor struct {
	UserID  int64
	PlantID int64
	Role    ActorRole
}

func (a Actor) validate() error {
	if a.UserID <= 0 || a.PlantID <= 0 {
		return fmt.Errorf("%w: actor identity is incomplete", ErrActorForbidden)
	}
	if a.Role != RoleMaintenance && a.Role != RoleAdmin {
		return fmt.Errorf("%w: role %q", ErrActorForbidden, a.Role)
	}
	return nil
}

type Asset struct {
	ID          int64
	PlantID     int64
	Code        string
	Description string
	Active      bool
	Version     int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type CheckRequirement struct {
	Key      string
	Required bool
}

type PartRequirement struct {
	Code     string
	Quantity int64
}

type CreateWorkOrderInput struct {
	AssetCode string
	Priority  Priority
	DueAt     *time.Time
	RequestID string
	Checks    []CheckRequirement
	Parts     []PartRequirement
}

type AssignWorkOrderInput struct {
	WorkOrderID     int64
	ExpectedVersion int64
	TechnicianID    int64
	RequestID       string
}

type MoveWorkOrderInput struct {
	WorkOrderID     int64
	ExpectedVersion int64
	RequestID       string
	Reason          string
}

type RecordCheckInput struct {
	WorkOrderID     int64
	ExpectedVersion int64
	CheckKey        string
	Passed          bool
	Finding         string
	RequestID       string
}

type Event struct {
	ID          int64
	WorkOrderID int64
	PlantID     int64
	From        Status
	To          Status
	OwnerID     *int64
	ActorID     *int64
	RequestID   string
	Action      string
	Details     map[string]any
	At          time.Time
}

type EscalationStatus string

const (
	EscalationQueued    EscalationStatus = "queued"
	EscalationLeased    EscalationStatus = "leased"
	EscalationRetryable EscalationStatus = "retryable"
	EscalationSucceeded EscalationStatus = "succeeded"
	EscalationFailed    EscalationStatus = "failed"
	EscalationCancelled EscalationStatus = "cancelled"
)

type EscalationJob struct {
	ID          int64
	PlantID     int64
	WorkOrderID int64
	Status      EscalationStatus
	Attempts    int
	AvailableAt time.Time
	LeaseOwner  *string
	LeaseUntil  *time.Time
	LastError   *string
	Version     int64
	CompletedAt *time.Time
}

type EscalationLease struct {
	Job   EscalationJob
	Token string
}

func normalizeRequestID(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) < 1 || len(value) > 128 {
		return "", fmt.Errorf("%w: request id must contain 1 to 128 characters", ErrInvalidInput)
	}
	return value, nil
}

func validPriority(priority Priority) bool {
	switch priority {
	case PriorityLow, PriorityNormal, PriorityHigh, PriorityCritical:
		return true
	default:
		return false
	}
}
