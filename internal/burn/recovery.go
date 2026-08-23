package burn

import "time"

type RecoveryJobStatus string

const (
	RecoveryPending    RecoveryJobStatus = "pending"
	RecoveryInProgress RecoveryJobStatus = "in_progress"
	RecoveryCompleted  RecoveryJobStatus = "completed"
)

type RecoveryJob struct {
	ID           int64
	BatchID      int64
	BatchVersion int64
	Status       RecoveryJobStatus
	Reason       string
	RequestedBy  *int64
	AssignedTo   *int64
	LeaseUntil   *time.Time
	Version      int64
	CreatedAt    time.Time
	CompletedAt  *time.Time
}

type RecoveryLease struct {
	Job   RecoveryJob
	Token string
}
