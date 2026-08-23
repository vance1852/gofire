package maintenance

import "time"

type Status string

const (
	Open       Status = "open"
	Assigned   Status = "assigned"
	InProgress Status = "in_progress"
	Blocked    Status = "blocked"
	Completed  Status = "completed"
	Cancelled  Status = "cancelled"
)

type Priority string

const (
	PriorityLow      Priority = "low"
	PriorityNormal   Priority = "normal"
	PriorityHigh     Priority = "high"
	PriorityCritical Priority = "critical"
)

type WorkOrder struct {
	ID              int64
	PlantID         int64
	AssetCode       string
	Priority        Priority
	Status          Status
	OwnerID         *int64
	DueAt           *time.Time
	Version         int64
	EscalationLevel int
	BlockedReason   *string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	CompletedAt     *time.Time
	CancelledAt     *time.Time
}
