package intake

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/lib/pq"
)

type PostgresCapacityRepository struct {
	DB *sql.DB
}

func (r PostgresCapacityRepository) OpenWindow(ctx context.Context, in OpenCapacityWindowInput, now time.Time) (CapacityWindow, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return CapacityWindow{}, err
	}
	defer tx.Rollback()

	var ownerPlantID int64
	var ownerActive bool
	err = tx.QueryRowContext(ctx, `SELECT plant_id,active FROM users WHERE id=$1 FOR SHARE`, in.CreatedBy).Scan(&ownerPlantID, &ownerActive)
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityWindow{}, fmt.Errorf("%w: id=%d", ErrCapacityOwnerNotFound, in.CreatedBy)
	}
	if err != nil {
		return CapacityWindow{}, fmt.Errorf("lock capacity window creator: %w", err)
	}
	if !ownerActive || ownerPlantID != in.PlantID {
		return CapacityWindow{}, fmt.Errorf("%w: creator=%d plant=%d", ErrCapacityOwnerNotEligible, in.CreatedBy, in.PlantID)
	}

	window, err := scanCapacityWindow(tx.QueryRowContext(ctx, `
		INSERT INTO intake_capacity_windows(
			plant_id,created_by,starts_at,ends_at,capacity_kg,reserved_kg,status,version,created_at,updated_at
		) VALUES($1,$2,$3,$4,$5,0,'open',1,$6,$6)
		RETURNING id,plant_id,created_by,starts_at,ends_at,capacity_kg,reserved_kg,status,version,created_at,updated_at`,
		in.PlantID, in.CreatedBy, in.StartsAt, in.EndsAt, in.CapacityKG, now))
	if isPostgresConstraint(err, "intake_capacity_windows_plant_interval_uk") {
		return CapacityWindow{}, fmt.Errorf("%w: plant=%d interval=%s/%s", ErrCapacityWindowConflict, in.PlantID, in.StartsAt, in.EndsAt)
	}
	if err != nil {
		return CapacityWindow{}, fmt.Errorf("insert capacity window: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return CapacityWindow{}, fmt.Errorf("commit capacity window: %w", err)
	}
	return window, nil
}

func (r PostgresCapacityRepository) Schedule(ctx context.Context, in ScheduleCapacityInput, now time.Time) (CapacityReservation, bool, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return CapacityReservation{}, false, err
	}
	defer tx.Rollback()

	var ownerPlantID int64
	var ownerActive bool
	err = tx.QueryRowContext(ctx, `SELECT plant_id,active FROM users WHERE id=$1 FOR UPDATE`, in.OwnerID).Scan(&ownerPlantID, &ownerActive)
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: id=%d", ErrCapacityOwnerNotFound, in.OwnerID)
	}
	if err != nil {
		return CapacityReservation{}, false, fmt.Errorf("lock reservation owner: %w", err)
	}
	if !ownerActive {
		return CapacityReservation{}, false, fmt.Errorf("%w: owner=%d is inactive", ErrCapacityOwnerNotEligible, in.OwnerID)
	}

	existing, err := scanCapacityReservation(tx.QueryRowContext(ctx, capacityReservationByRequestSQL, in.OwnerID, in.RequestKey))
	if err == nil {
		if !sameScheduleRequest(existing, in) {
			return CapacityReservation{}, false, fmt.Errorf("%w: owner=%d request_key=%q", ErrScheduleIdempotencyConflict, in.OwnerID, in.RequestKey)
		}
		if err := tx.Commit(); err != nil {
			return CapacityReservation{}, false, fmt.Errorf("commit schedule replay: %w", err)
		}
		return existing, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("load schedule idempotency record: %w", err)
	}

	window, err := scanCapacityWindow(tx.QueryRowContext(ctx, capacityWindowForUpdateSQL, in.WindowID))
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: id=%d", ErrCapacityWindowNotFound, in.WindowID)
	}
	if err != nil {
		return CapacityReservation{}, false, fmt.Errorf("lock capacity window: %w", err)
	}
	if window.Status != CapacityWindowOpen || !window.EndsAt.After(now) {
		return CapacityReservation{}, false, fmt.Errorf("%w: id=%d status=%s", ErrCapacityWindowClosed, window.ID, window.Status)
	}
	if window.PlantID != ownerPlantID {
		return CapacityReservation{}, false, fmt.Errorf("%w: owner=%d window=%d", ErrCapacityOwnerNotEligible, in.OwnerID, window.ID)
	}

	var contractPlantID int64
	var contractMaxDailyKG float64
	var contractActive bool
	err = tx.QueryRowContext(ctx, `SELECT plant_id,max_daily_kg,active FROM waste_contracts WHERE id=$1 FOR SHARE`, in.ContractID).Scan(&contractPlantID, &contractMaxDailyKG, &contractActive)
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: id=%d", ErrCapacityContractNotFound, in.ContractID)
	}
	if err != nil {
		return CapacityReservation{}, false, fmt.Errorf("lock waste contract: %w", err)
	}
	if !contractActive || contractPlantID != window.PlantID || in.Kilograms > contractMaxDailyKG {
		return CapacityReservation{}, false, fmt.Errorf("%w: contract=%d window=%d", ErrCapacityContractNotEligible, in.ContractID, window.ID)
	}

	var resultingReservedKG float64
	var resultingWindowVersion int64
	err = tx.QueryRowContext(ctx, `
		UPDATE intake_capacity_windows
		SET reserved_kg=reserved_kg+$1,version=version+1,updated_at=$2
		WHERE id=$3 AND status='open' AND reserved_kg+$1<=capacity_kg
		RETURNING reserved_kg,version`, in.Kilograms, now, in.WindowID).Scan(&resultingReservedKG, &resultingWindowVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: window=%d requested_kg=%.3f remaining_kg=%.3f", ErrCapacityExceeded, window.ID, in.Kilograms, window.RemainingKG())
	}
	if err != nil {
		return CapacityReservation{}, false, fmt.Errorf("reserve capacity window: %w", err)
	}
	if resultingReservedKG > window.CapacityKG || resultingWindowVersion != window.Version+1 {
		return CapacityReservation{}, false, fmt.Errorf("%w: window=%d", ErrCapacityInvariant, window.ID)
	}

	reservation, err := scanCapacityReservation(tx.QueryRowContext(ctx, `
		INSERT INTO intake_reservations(
			window_id,contract_id,owner_id,request_key,external_ref,reserved_kg,status,version,created_at,updated_at
		) VALUES($1,$2,$3,$4,$5,$6,'reserved',1,$7,$7)
		RETURNING `+capacityReservationColumns,
		in.WindowID, in.ContractID, in.OwnerID, in.RequestKey, in.ExternalRef, in.Kilograms, now))
	if isPostgresConstraint(err, "intake_reservations_owner_request_uk") {
		return CapacityReservation{}, false, fmt.Errorf("%w: owner=%d request_key=%q", ErrScheduleIdempotencyConflict, in.OwnerID, in.RequestKey)
	}
	if isPostgresConstraint(err, "intake_reservations_active_external_uidx") {
		return CapacityReservation{}, false, fmt.Errorf("%w: contract=%d external_ref=%q", ErrCapacityReservationConflict, in.ContractID, in.ExternalRef)
	}
	if err != nil {
		return CapacityReservation{}, false, fmt.Errorf("insert intake reservation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return CapacityReservation{}, false, fmt.Errorf("commit intake reservation: %w", err)
	}
	return reservation, false, nil
}

func (r PostgresCapacityRepository) Cancel(ctx context.Context, in CancelCapacityInput, now time.Time) (CapacityReservation, bool, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return CapacityReservation{}, false, err
	}
	defer tx.Rollback()

	reservation, err := scanCapacityReservation(tx.QueryRowContext(ctx, capacityReservationForUpdateSQL, in.ReservationID))
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: id=%d", ErrCapacityReservationNotFound, in.ReservationID)
	}
	if err != nil {
		return CapacityReservation{}, false, fmt.Errorf("lock intake reservation: %w", err)
	}
	if reservation.OwnerID != in.OwnerID {
		return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d owner=%d", ErrCapacityReservationOwner, reservation.ID, in.OwnerID)
	}
	if reservation.Status == CapacityCancelled {
		if sameCancellationRequest(reservation, in) {
			if err := tx.Commit(); err != nil {
				return CapacityReservation{}, false, fmt.Errorf("commit cancellation replay: %w", err)
			}
			return reservation, true, nil
		}
		if reservation.CancelRequestKey != nil && *reservation.CancelRequestKey == in.RequestKey {
			return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d request_key=%q", ErrCancelIdempotencyConflict, reservation.ID, in.RequestKey)
		}
		return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d status=%s", ErrCapacityReservationState, reservation.ID, reservation.Status)
	}
	if reservation.Status != CapacityReserved {
		return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d status=%s", ErrCapacityReservationState, reservation.ID, reservation.Status)
	}
	if reservation.Version != in.ExpectedVersion {
		return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d expected=%d current=%d", ErrCapacityReservationVersion, reservation.ID, in.ExpectedVersion, reservation.Version)
	}

	if _, err = scanCapacityWindow(tx.QueryRowContext(ctx, capacityWindowForUpdateSQL, reservation.WindowID)); errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: id=%d", ErrCapacityWindowNotFound, reservation.WindowID)
	} else if err != nil {
		return CapacityReservation{}, false, fmt.Errorf("lock capacity window for cancellation: %w", err)
	}

	updated, err := scanCapacityReservation(tx.QueryRowContext(ctx, `
		UPDATE intake_reservations
		SET status='cancelled',version=version+1,cancelled_by=$1,cancel_request_key=$2,
			cancel_expected_version=$3,cancelled_at=$4,updated_at=$4
		WHERE id=$5 AND owner_id=$1 AND version=$3 AND status='reserved'
		RETURNING `+capacityReservationColumns,
		in.OwnerID, in.RequestKey, in.ExpectedVersion, now, in.ReservationID))
	if isPostgresConstraint(err, "intake_reservations_owner_cancel_request_uidx") {
		return CapacityReservation{}, false, fmt.Errorf("%w: owner=%d request_key=%q", ErrCancelIdempotencyConflict, in.OwnerID, in.RequestKey)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d", ErrCapacityReservationVersion, in.ReservationID)
	}
	if err != nil {
		return CapacityReservation{}, false, fmt.Errorf("cancel intake reservation: %w", err)
	}

	var resultingReservedKG float64
	err = tx.QueryRowContext(ctx, `
		UPDATE intake_capacity_windows
		SET reserved_kg=reserved_kg-$1,version=version+1,updated_at=$2
		WHERE id=$3 AND reserved_kg>=$1
		RETURNING reserved_kg`, reservation.ReservedKG, now, reservation.WindowID).Scan(&resultingReservedKG)
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: window=%d reservation=%d", ErrCapacityInvariant, reservation.WindowID, reservation.ID)
	}
	if err != nil {
		return CapacityReservation{}, false, fmt.Errorf("release intake capacity: %w", err)
	}
	if resultingReservedKG < 0 && math.Abs(resultingReservedKG) > 0.000000001 {
		return CapacityReservation{}, false, fmt.Errorf("%w: window=%d reserved_kg=%.3f", ErrCapacityInvariant, reservation.WindowID, resultingReservedKG)
	}
	if err := tx.Commit(); err != nil {
		return CapacityReservation{}, false, fmt.Errorf("commit intake cancellation: %w", err)
	}
	return updated, false, nil
}

func (r PostgresCapacityRepository) Reservation(ctx context.Context, id int64) (CapacityReservation, error) {
	if r.DB == nil {
		return CapacityReservation{}, ErrCapacityRepositoryUnavailable
	}
	reservation, err := scanCapacityReservation(r.DB.QueryRowContext(ctx, `SELECT `+capacityReservationColumns+` FROM intake_reservations WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, fmt.Errorf("%w: id=%d", ErrCapacityReservationNotFound, id)
	}
	if err != nil {
		return CapacityReservation{}, fmt.Errorf("query intake reservation: %w", err)
	}
	return reservation, nil
}

func (r PostgresCapacityRepository) Window(ctx context.Context, id int64) (CapacityWindow, error) {
	if r.DB == nil {
		return CapacityWindow{}, ErrCapacityRepositoryUnavailable
	}
	window, err := scanCapacityWindow(r.DB.QueryRowContext(ctx, `
		SELECT id,plant_id,created_by,starts_at,ends_at,capacity_kg,reserved_kg,status,version,created_at,updated_at
		FROM intake_capacity_windows WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityWindow{}, fmt.Errorf("%w: id=%d", ErrCapacityWindowNotFound, id)
	}
	if err != nil {
		return CapacityWindow{}, fmt.Errorf("query intake capacity window: %w", err)
	}
	return window, nil
}

func (r PostgresCapacityRepository) begin(ctx context.Context) (*sql.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.DB == nil {
		return nil, ErrCapacityRepositoryUnavailable
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, fmt.Errorf("begin intake capacity transaction: %w", err)
	}
	return tx, nil
}

const capacityReservationColumns = `
	id,window_id,contract_id,owner_id,request_key,external_ref,reserved_kg,status,version,
	cancelled_by,cancel_request_key,cancel_expected_version,created_at,updated_at,cancelled_at`

const capacityReservationByRequestSQL = `SELECT ` + capacityReservationColumns + `
	FROM intake_reservations WHERE owner_id=$1 AND request_key=$2`

const capacityReservationForUpdateSQL = `SELECT ` + capacityReservationColumns + `
	FROM intake_reservations WHERE id=$1 FOR UPDATE`

const capacityWindowForUpdateSQL = `
	SELECT id,plant_id,created_by,starts_at,ends_at,capacity_kg,reserved_kg,status,version,created_at,updated_at
	FROM intake_capacity_windows WHERE id=$1 FOR UPDATE`

type capacityScanner interface {
	Scan(...any) error
}

func scanCapacityWindow(scanner capacityScanner) (CapacityWindow, error) {
	var window CapacityWindow
	err := scanner.Scan(
		&window.ID,
		&window.PlantID,
		&window.CreatedBy,
		&window.StartsAt,
		&window.EndsAt,
		&window.CapacityKG,
		&window.ReservedKG,
		&window.Status,
		&window.Version,
		&window.CreatedAt,
		&window.UpdatedAt,
	)
	return window, err
}

func scanCapacityReservation(scanner capacityScanner) (CapacityReservation, error) {
	var reservation CapacityReservation
	var cancelledBy, cancelExpectedVersion sql.NullInt64
	var cancelRequestKey sql.NullString
	var cancelledAt sql.NullTime
	err := scanner.Scan(
		&reservation.ID,
		&reservation.WindowID,
		&reservation.ContractID,
		&reservation.OwnerID,
		&reservation.RequestKey,
		&reservation.ExternalRef,
		&reservation.ReservedKG,
		&reservation.Status,
		&reservation.Version,
		&cancelledBy,
		&cancelRequestKey,
		&cancelExpectedVersion,
		&reservation.CreatedAt,
		&reservation.UpdatedAt,
		&cancelledAt,
	)
	if err != nil {
		return CapacityReservation{}, err
	}
	if cancelledBy.Valid {
		value := cancelledBy.Int64
		reservation.CancelledBy = &value
	}
	if cancelRequestKey.Valid {
		value := cancelRequestKey.String
		reservation.CancelRequestKey = &value
	}
	if cancelExpectedVersion.Valid {
		value := cancelExpectedVersion.Int64
		reservation.CancelExpectedVersion = &value
	}
	if cancelledAt.Valid {
		value := cancelledAt.Time
		reservation.CancelledAt = &value
	}
	return reservation, nil
}

func sameScheduleRequest(reservation CapacityReservation, in ScheduleCapacityInput) bool {
	return reservation.WindowID == in.WindowID &&
		reservation.ContractID == in.ContractID &&
		reservation.OwnerID == in.OwnerID &&
		reservation.RequestKey == in.RequestKey &&
		reservation.ExternalRef == in.ExternalRef &&
		math.Abs(reservation.ReservedKG-in.Kilograms) <= 0.000000001
}

func sameCancellationRequest(reservation CapacityReservation, in CancelCapacityInput) bool {
	return reservation.CancelledBy != nil && *reservation.CancelledBy == in.OwnerID &&
		reservation.CancelRequestKey != nil && *reservation.CancelRequestKey == in.RequestKey &&
		reservation.CancelExpectedVersion != nil && *reservation.CancelExpectedVersion == in.ExpectedVersion
}

func isPostgresConstraint(err error, constraint string) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && string(pqErr.Code) == "23505" && pqErr.Constraint == constraint
}
