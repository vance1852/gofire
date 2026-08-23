package intake

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/vance1852/gofire/internal/audit"
)

var (
	ErrDeliveryNotFound       = errors.New("delivery not found")
	ErrDeliveryNotArrived     = errors.New("delivery not arrived")
	ErrDeliveryVersion        = errors.New("delivery version conflict")
	ErrDeliveryAlreadyWeighed = errors.New("delivery already weighed")
	ErrInvalidNetWeight       = errors.New("invalid net weight")
	ErrOperatorNotFound       = errors.New("operator not found")
)

const acceptAuditAction = "delivery.accept"

type Status string

const (
	Scheduled Status = "scheduled"
	Arrived   Status = "arrived"
	Accepted  Status = "accepted"
	Rejected  Status = "rejected"
	Cancelled Status = "cancelled"
)

type Delivery struct {
	ID, ContractID, Version int64
	ExternalRef             string
	Status                  Status
	DeclaredKG              float64
}

// Service retains its original shape so existing callers that construct it
// with Service{DB: db} remain source-compatible. Audit writes use the same DB
// transaction internally and need no additional wiring.
type Service struct{ DB *sql.DB }

func (s Service) Arrive(ctx context.Context, id, version int64, at time.Time) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE waste_deliveries SET status='arrived',arrived_at=$1,version=version+1 WHERE id=$2 AND version=$3 AND status='scheduled'`, at, id, version)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("delivery cannot arrive")
	}
	return nil
}

// Accept preserves the original public API and supplies a stable correlation
// ID when the older caller has no request-ID parameter.
func (s Service) Accept(ctx context.Context, id, version int64, netKG float64, operatorID int64, at time.Time) error {
	requestID := fmt.Sprintf("intake.accept.%d.%d.%d", id, version, at.UnixNano())
	return s.AcceptWithRequestID(ctx, requestID, id, version, netKG, operatorID, at)
}

// AcceptWithRequestID accepts an arrived delivery and records the business
// result in audit_events. The weighing row, delivery transition and success or
// expected-rejection audit all use one PostgreSQL transaction.
func (s Service) AcceptWithRequestID(ctx context.Context, requestID string, id, version int64, netKG float64, operatorID int64, at time.Time) error {
	if s.DB == nil {
		return fmt.Errorf("intake database is nil")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	objectID := strconv.FormatInt(id, 10)
	var status, externalRef string
	var currentVersion, plantID int64
	err = tx.QueryRowContext(ctx, `SELECT d.status,d.version,d.external_ref,c.plant_id FROM waste_deliveries d JOIN waste_contracts c ON c.id=d.contract_id WHERE d.id=$1 FOR UPDATE OF d`, id).Scan(&status, &currentVersion, &externalRef, &plantID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return s.recordAcceptanceFailure(ctx, tx, requestID, objectID, nil, id, version, netKG, status, fmt.Errorf("%w: id=%d", ErrDeliveryNotFound, id))
		}
		return err
	}

	var operatorExists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND plant_id=$2 AND active)`, operatorID, plantID).Scan(&operatorExists); err != nil {
		return err
	}
	var actor *int64
	if operatorExists {
		actor = &operatorID
	}

	if version != currentVersion {
		return s.recordAcceptanceFailure(ctx, tx, requestID, objectID, actor, id, version, netKG, status, fmt.Errorf("%w: expected=%d current=%d", ErrDeliveryVersion, version, currentVersion))
	}
	if status != string(Arrived) {
		return s.recordAcceptanceFailure(ctx, tx, requestID, objectID, actor, id, version, netKG, status, fmt.Errorf("%w: status=%s", ErrDeliveryNotArrived, status))
	}
	if math.IsNaN(netKG) || math.IsInf(netKG, 0) || netKG <= 0 {
		return s.recordAcceptanceFailure(ctx, tx, requestID, objectID, actor, id, version, netKG, status, ErrInvalidNetWeight)
	}
	if !operatorExists {
		return s.recordAcceptanceFailure(ctx, tx, requestID, objectID, nil, id, version, netKG, status, fmt.Errorf("%w: id=%d", ErrOperatorNotFound, operatorID))
	}

	var alreadyWeighed bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM weighings WHERE delivery_id=$1)`, id).Scan(&alreadyWeighed); err != nil {
		return err
	}
	if alreadyWeighed {
		return s.recordAcceptanceFailure(ctx, tx, requestID, objectID, actor, id, version, netKG, status, ErrDeliveryAlreadyWeighed)
	}

	if _, err = tx.ExecContext(ctx, `INSERT INTO weighings(delivery_id,gross_kg,tare_kg,operator_id,measured_at) VALUES($1,$2,0,$3,$4)`, id, netKG, operatorID, at); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE waste_deliveries SET status='accepted',accepted_at=$1,version=version+1 WHERE id=$2 AND version=$3 AND status='arrived'`, at, id, version)
	if err != nil {
		return err
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if updated != 1 {
		return s.recordAcceptanceFailure(ctx, tx, requestID, objectID, actor, id, version, netKG, status, fmt.Errorf("%w: delivery update affected %d rows", ErrDeliveryVersion, updated))
	}

	auditService := audit.Service{Repository: audit.Repository{DB: s.DB}}
	if err = auditService.SuccessTx(ctx, tx, requestID, "waste_delivery", objectID, acceptAuditAction, actor, map[string]any{
		"external_ref":      externalRef,
		"previous_version":  version,
		"resulting_version": version + 1,
		"net_kg":            netKG,
		"accepted_at":       at.UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return fmt.Errorf("record acceptance audit: %w", err)
	}
	return tx.Commit()
}

func (s Service) recordAcceptanceFailure(ctx context.Context, tx *sql.Tx, requestID, objectID string, actor *int64, id, version int64, netKG float64, status string, cause error) error {
	value := any(netKG)
	if math.IsNaN(netKG) || math.IsInf(netKG, 0) {
		value = fmt.Sprintf("%v", netKG)
	}
	details := map[string]any{
		"delivery_id":       id,
		"requested_version": version,
		"status":            status,
		"net_kg":            value,
		"reason":            cause.Error(),
	}
	auditService := audit.Service{Repository: audit.Repository{DB: s.DB}}
	if err := auditService.FailureTx(ctx, tx, requestID, "waste_delivery", objectID, acceptAuditAction, actor, details); err != nil {
		_ = tx.Rollback()
		return errors.Join(cause, fmt.Errorf("record acceptance failure audit: %w", err))
	}
	if err := tx.Commit(); err != nil {
		return errors.Join(cause, fmt.Errorf("commit acceptance failure audit: %w", err))
	}
	return cause
}
