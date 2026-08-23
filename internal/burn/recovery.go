package burn

import (
	"fmt"
	"time"
)

type RecoveryAction string

const (
	RecoverResume  RecoveryAction = "resume"
	RecoverAbort   RecoveryAction = "abort"
	RecoverInspect RecoveryAction = "inspect"
)

type RecoveryJobStatus string

const (
	RecoveryPending    RecoveryJobStatus = "pending"
	RecoveryInProgress RecoveryJobStatus = "in_progress"
	RecoveryCompleted  RecoveryJobStatus = "completed"
	RecoveryCancelled  RecoveryJobStatus = "cancelled"
)

type RecoveryJob struct {
	ID          int64
	BatchID     int64
	Status      RecoveryJobStatus
	Reason      string
	RequestedBy *int64
	AssignedTo  *int64
	LeaseToken  *string
	LeaseUntil  *time.Time
	Version     int64
	CreatedAt   time.Time
	CompletedAt *time.Time
}

type RecoveryRecord struct {
	BatchID    int64
	Previous   Status
	Action     RecoveryAction
	OperatorID int64
	At         time.Time
	Notes      string
}

func (r RecoveryRecord) Validate() error {
	if r.BatchID <= 0 || r.OperatorID <= 0 || r.At.IsZero() {
		return fmt.Errorf("recovery record incomplete")
	}
	if r.Action != RecoverResume && r.Action != RecoverAbort && r.Action != RecoverInspect {
		return fmt.Errorf("unknown recovery action")
	}
	return nil
}
func RecoverBatch(b Batch, action RecoveryAction, operator int64, at time.Time) (Batch, RecoveryRecord, error) {
	record := RecoveryRecord{BatchID: b.ID, Previous: b.Status, Action: action, OperatorID: operator, At: at}
	if err := record.Validate(); err != nil {
		return b, record, err
	}
	switch action {
	case RecoverResume:
		if b.Status != Aborted {
			return b, record, fmt.Errorf("only aborted batches can resume")
		}
		b.Status = Queued
		b.Version++
	case RecoverAbort:
		if b.Status == Completed {
			return b, record, fmt.Errorf("completed batch cannot abort")
		}
		b.Status = Aborted
		b.Version++
	case RecoverInspect:
	}
	return b, record, nil
}
func RecoveryDeadline(at time.Time) time.Time { return at.Add(30 * time.Minute) }
func RecoveryOverdue(at, now time.Time) bool  { return now.After(RecoveryDeadline(at)) }
