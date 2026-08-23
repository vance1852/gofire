package intake

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/lib/pq"
	"github.com/vance1852/gofire/internal/audit"
)

const (
	openWindowAuditAction = "intake.capacity_window.open"
	scheduleAuditAction   = "intake.reservation.schedule"
	cancelAuditAction     = "intake.reservation.cancel"
)

type PostgresCapacityRepository struct {
	DB *sql.DB
}

func (r PostgresCapacityRepository) CancelScheduledDelivery(ctx context.Context, actor Actor, reservationID int64) error {
	result, err := r.DB.ExecContext(ctx, `
		UPDATE waste_deliveries delivery
		SET status='cancelled',version=delivery.version+1
		FROM intake_reservations reservation
		WHERE reservation.id=$1 AND reservation.owner_id=$2 AND reservation.plant_id=$3
		  AND delivery.id=reservation.delivery_id AND delivery.status='scheduled'`,
		reservationID, actor.UserID, actor.PlantID)
	if err != nil {
		return capacityDatabaseError(ctx, "cancel scheduled delivery before reservation", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return capacityDatabaseError(ctx, "inspect scheduled delivery cancellation", err)
	}
	if affected != 1 {
		return fmt.Errorf("%w: reservation=%d", ErrCapacityDeliveryState, reservationID)
	}
	return nil
}

func (r PostgresCapacityRepository) OpenWindow(ctx context.Context, actor Actor, in OpenCapacityWindowInput) (CapacityWindow, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return CapacityWindow{}, err
	}
	defer tx.Rollback()

	timezone, err := lockCapacityActor(ctx, tx, actor, CapacityRoleCompliance, CapacityRoleAdmin)
	if err != nil {
		return CapacityWindow{}, err
	}
	now, err := databaseClock(ctx, tx)
	if err != nil {
		return CapacityWindow{}, err
	}
	if !in.EndsAt.After(now) {
		return CapacityWindow{}, fmt.Errorf("%w: capacity window must end in the future", ErrCapacityInvalidInput)
	}
	var oneServiceDate bool
	if err := tx.QueryRowContext(ctx, `
		SELECT ($1::timestamptz AT TIME ZONE $3::text)::date =
		       (($2::timestamptz - interval '1 microsecond') AT TIME ZONE $3::text)::date`,
		in.StartsAt, in.EndsAt, timezone).Scan(&oneServiceDate); err != nil {
		return CapacityWindow{}, capacityDatabaseError(ctx, "validate capacity window service date", err)
	}
	if !oneServiceDate {
		return CapacityWindow{}, fmt.Errorf("%w: capacity window must stay within one plant service date", ErrCapacityInvalidInput)
	}

	window, err := scanCapacityWindow(tx.QueryRowContext(ctx, `
		INSERT INTO intake_capacity_windows(
			plant_id,created_by,starts_at,ends_at,service_date,service_timezone,
			capacity_grams,reserved_grams,status,version,created_at,updated_at
		) VALUES($1,$2,$3,$4,($3 AT TIME ZONE $5)::date,$5,$6,0,'open',1,$7,$7)
		RETURNING `+capacityWindowColumns,
		actor.PlantID, actor.UserID, in.StartsAt, in.EndsAt, timezone, in.CapacityGrams, now))
	if postgresConstraint(err, "intake_capacity_windows_no_overlap_excl", "23P01") {
		return CapacityWindow{}, fmt.Errorf("%w: plant=%d interval=%s/%s", ErrCapacityWindowConflict, actor.PlantID, in.StartsAt, in.EndsAt)
	}
	if err != nil {
		return CapacityWindow{}, capacityDatabaseError(ctx, "insert capacity window", err)
	}
	if err := appendCapacityAudit(ctx, tx, in.RequestID, "intake_capacity_window", window.ID, openWindowAuditAction, actor, map[string]any{
		"plant_id":         actor.PlantID,
		"starts_at":        window.StartsAt.UTC().Format(time.RFC3339Nano),
		"ends_at":          window.EndsAt.UTC().Format(time.RFC3339Nano),
		"service_date":     formatServiceDate(window.ServiceDate),
		"service_timezone": window.ServiceTimezone,
		"capacity_grams":   window.CapacityGrams,
	}); err != nil {
		return CapacityWindow{}, err
	}
	if err := tx.Commit(); err != nil {
		return CapacityWindow{}, capacityDatabaseError(ctx, "commit capacity window", err)
	}
	return window, nil
}

func (r PostgresCapacityRepository) Schedule(ctx context.Context, actor Actor, in ScheduleCapacityInput) (CapacityReservation, bool, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return CapacityReservation{}, false, err
	}
	defer tx.Rollback()

	if _, err = lockCapacityActor(ctx, tx, actor, CapacityRoleOperator, CapacityRoleCompliance, CapacityRoleAdmin); err != nil {
		return CapacityReservation{}, false, err
	}
	early, err := scanCapacityReservation(tx.QueryRowContext(ctx, capacityReservationByRequestLookupSQL, actor.UserID, in.RequestKey))
	if err == nil {
		if !sameScheduleRequest(early, actor, in) {
			return CapacityReservation{}, false, fmt.Errorf("%w: actor=%d request_key=%q", ErrScheduleIdempotencyConflict, actor.UserID, in.RequestKey)
		}
		if err := tx.Commit(); err != nil {
			return CapacityReservation{}, false, capacityDatabaseError(ctx, "commit early schedule replay", err)
		}
		return early, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "load early schedule idempotency record", err)
	}
	window, err := scanCapacityWindow(tx.QueryRowContext(ctx, capacityWindowForUpdateSQL, in.WindowID))
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: id=%d", ErrCapacityWindowNotFound, in.WindowID)
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "lock capacity window", err)
	}
	if window.PlantID != actor.PlantID {
		return CapacityReservation{}, false, fmt.Errorf("%w: actor=%d window=%d", ErrCapacityActorNotEligible, actor.UserID, window.ID)
	}

	contract, err := lockCapacityContract(ctx, tx, in.ContractID)
	if err != nil {
		return CapacityReservation{}, false, err
	}
	ledger, err := lockDailyCapacity(ctx, tx, actor.PlantID, contract, window.ServiceDate)
	if err != nil {
		return CapacityReservation{}, false, err
	}
	now, err := databaseClock(ctx, tx)
	if err != nil {
		return CapacityReservation{}, false, err
	}
	existing, err := scanCapacityReservation(tx.QueryRowContext(ctx, capacityReservationByRequestSQL, actor.UserID, in.RequestKey))
	if err == nil {
		if !sameScheduleRequest(existing, actor, in) {
			return CapacityReservation{}, false, fmt.Errorf("%w: actor=%d request_key=%q", ErrScheduleIdempotencyConflict, actor.UserID, in.RequestKey)
		}
		if err := tx.Commit(); err != nil {
			return CapacityReservation{}, false, capacityDatabaseError(ctx, "commit schedule replay", err)
		}
		return existing, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "load schedule idempotency record", err)
	}
	if !contract.Active || contract.PlantID != actor.PlantID {
		return CapacityReservation{}, false, fmt.Errorf("%w: contract=%d window=%d", ErrCapacityContractNotEligible, in.ContractID, window.ID)
	}
	if window.Status != CapacityWindowOpen || !window.EndsAt.After(now) {
		return CapacityReservation{}, false, fmt.Errorf("%w: id=%d status=%s", ErrCapacityWindowClosed, window.ID, window.Status)
	}

	if in.Grams > window.RemainingGrams() {
		return CapacityReservation{}, false, fmt.Errorf("%w: window=%d requested_grams=%d remaining_grams=%d", ErrCapacityExceeded, window.ID, in.Grams, window.RemainingGrams())
	}
	if in.Grams > ledger.LimitGrams-ledger.ReservedGrams {
		return CapacityReservation{}, false, fmt.Errorf("%w: contract=%d service_date=%s requested_grams=%d remaining_grams=%d", ErrContractDailyCapacityExceeded, contract.ID, formatServiceDate(window.ServiceDate), in.Grams, ledger.LimitGrams-ledger.ReservedGrams)
	}

	var resultingWindowReserved, resultingWindowVersion int64
	err = tx.QueryRowContext(ctx, `
		UPDATE intake_capacity_windows
		SET reserved_grams=reserved_grams+$1,version=version+1,updated_at=$2
		WHERE id=$3 AND plant_id=$4 AND status='open' AND reserved_grams+$1<=capacity_grams
		RETURNING reserved_grams,version`, in.Grams, now, window.ID, actor.PlantID).Scan(&resultingWindowReserved, &resultingWindowVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: window=%d", ErrCapacityExceeded, window.ID)
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "reserve capacity window", err)
	}
	if resultingWindowReserved > window.CapacityGrams || resultingWindowVersion != window.Version+1 {
		return CapacityReservation{}, false, fmt.Errorf("%w: window=%d", ErrCapacityInvariant, window.ID)
	}

	var resultingDailyReserved int64
	err = tx.QueryRowContext(ctx, `
		UPDATE intake_contract_daily_capacity
		SET reserved_grams=reserved_grams+$1,version=version+1,updated_at=$2
		WHERE plant_id=$3 AND contract_id=$4 AND service_date=$5
		  AND reserved_grams+$1<=limit_grams
		RETURNING reserved_grams`, in.Grams, now, actor.PlantID, contract.ID, window.ServiceDate).Scan(&resultingDailyReserved)
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: contract=%d service_date=%s", ErrContractDailyCapacityExceeded, contract.ID, formatServiceDate(window.ServiceDate))
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "reserve contract daily capacity", err)
	}

	var deliveryID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO waste_deliveries(contract_id,plant_id,service_date,external_ref,status,declared_grams,created_at)
		VALUES($1,$2,$3,$4,'scheduled',$5,$6)
		RETURNING id`, contract.ID, actor.PlantID, window.ServiceDate, in.ExternalRef, in.Grams, now).Scan(&deliveryID)
	if postgresConstraint(err, "waste_deliveries_active_external_ref_uidx", "23505") ||
		postgresConstraint(err, "waste_deliveries_contract_id_external_ref_key", "23505") {
		return CapacityReservation{}, false, fmt.Errorf("%w: contract=%d external_ref=%q", ErrCapacityReservationConflict, contract.ID, in.ExternalRef)
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "insert scheduled waste delivery", err)
	}

	reservation, err := scanCapacityReservation(tx.QueryRowContext(ctx, `
		INSERT INTO intake_reservations(
			plant_id,window_id,contract_id,delivery_id,owner_id,service_date,request_key,
			external_ref,reserved_grams,status,version,created_at,updated_at
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'reserved',1,$10,$10)
		RETURNING `+capacityReservationColumns,
		actor.PlantID, window.ID, contract.ID, deliveryID, actor.UserID, window.ServiceDate,
		in.RequestKey, in.ExternalRef, in.Grams, now))
	if postgresConstraint(err, "intake_reservations_owner_request_uk", "23505") {
		return CapacityReservation{}, false, fmt.Errorf("%w: actor=%d request_key=%q", ErrScheduleIdempotencyConflict, actor.UserID, in.RequestKey)
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "insert intake reservation", err)
	}
	if err := appendCapacityAudit(ctx, tx, in.RequestID, "intake_reservation", reservation.ID, scheduleAuditAction, actor, map[string]any{
		"window_id":          window.ID,
		"contract_id":        contract.ID,
		"delivery_id":        deliveryID,
		"service_date":       formatServiceDate(window.ServiceDate),
		"reserved_grams":     in.Grams,
		"window_reserved":    resultingWindowReserved,
		"contract_reserved":  resultingDailyReserved,
		"external_reference": in.ExternalRef,
	}); err != nil {
		return CapacityReservation{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "commit intake reservation", err)
	}
	return reservation, false, nil
}

func (r PostgresCapacityRepository) Cancel(ctx context.Context, actor Actor, in CancelCapacityInput) (CapacityReservation, bool, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return CapacityReservation{}, false, err
	}
	defer tx.Rollback()

	if _, err = lockCapacityActor(ctx, tx, actor, CapacityRoleOperator, CapacityRoleCompliance, CapacityRoleAdmin); err != nil {
		return CapacityReservation{}, false, err
	}
	var plantID, windowID, contractID int64
	var serviceDate time.Time
	err = tx.QueryRowContext(ctx, `SELECT plant_id,window_id,contract_id,service_date FROM intake_reservations WHERE id=$1`, in.ReservationID).Scan(&plantID, &windowID, &contractID, &serviceDate)
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: id=%d", ErrCapacityReservationNotFound, in.ReservationID)
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "locate intake reservation", err)
	}
	if plantID != actor.PlantID {
		return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d actor=%d", ErrCapacityReservationOwner, in.ReservationID, actor.UserID)
	}

	window, err := scanCapacityWindow(tx.QueryRowContext(ctx, capacityWindowForUpdateSQL, windowID))
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: id=%d", ErrCapacityWindowNotFound, windowID)
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "lock capacity window for cancellation", err)
	}
	contract, err := lockCapacityContract(ctx, tx, contractID)
	if err != nil {
		return CapacityReservation{}, false, err
	}
	ledger, err := lockExistingDailyCapacity(ctx, tx, plantID, contractID, serviceDate)
	if err != nil {
		return CapacityReservation{}, false, err
	}
	reservation, err := scanCapacityReservation(tx.QueryRowContext(ctx, capacityReservationForUpdateSQL, in.ReservationID))
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: id=%d", ErrCapacityReservationNotFound, in.ReservationID)
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "lock intake reservation", err)
	}
	if reservation.PlantID != actor.PlantID || reservation.WindowID != window.ID || reservation.ContractID != contract.ID || !sameServiceDate(reservation.ServiceDate, serviceDate) {
		return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d lock metadata changed", ErrCapacityInvariant, reservation.ID)
	}
	if actor.Role == CapacityRoleOperator && reservation.OwnerID != actor.UserID {
		return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d actor=%d", ErrCapacityReservationOwner, reservation.ID, actor.UserID)
	}

	var deliveryStatus string
	var deliveryVersion int64
	err = tx.QueryRowContext(ctx, `SELECT status,version FROM waste_deliveries WHERE id=$1 AND plant_id=$2 AND contract_id=$3 FOR UPDATE`, reservation.DeliveryID, actor.PlantID, reservation.ContractID).Scan(&deliveryStatus, &deliveryVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d delivery=%d", ErrCapacityInvariant, reservation.ID, reservation.DeliveryID)
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "lock scheduled waste delivery", err)
	}
	now, err := databaseClock(ctx, tx)
	if err != nil {
		return CapacityReservation{}, false, err
	}

	if reservation.Status == CapacityCancelled {
		if sameCancellationRequest(reservation, actor, in) && deliveryStatus == string(Cancelled) {
			if err := tx.Commit(); err != nil {
				return CapacityReservation{}, false, capacityDatabaseError(ctx, "commit cancellation replay", err)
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
	if deliveryStatus != string(Scheduled) {
		return CapacityReservation{}, false, fmt.Errorf("%w: delivery=%d status=%s", ErrCapacityDeliveryState, reservation.DeliveryID, deliveryStatus)
	}
	if window.ReservedGrams < reservation.ReservedGrams || ledger.ReservedGrams < reservation.ReservedGrams {
		return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d exceeds locked counters", ErrCapacityInvariant, reservation.ID)
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE waste_deliveries SET status='cancelled',version=version+1
		WHERE id=$1 AND plant_id=$2 AND contract_id=$3 AND version=$4 AND status='scheduled'`,
		reservation.DeliveryID, actor.PlantID, reservation.ContractID, deliveryVersion)
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "cancel scheduled waste delivery", err)
	}
	if affected, affectedErr := result.RowsAffected(); affectedErr != nil || affected != 1 {
		if affectedErr != nil {
			return CapacityReservation{}, false, capacityDatabaseError(ctx, "inspect cancelled waste delivery", affectedErr)
		}
		return CapacityReservation{}, false, fmt.Errorf("%w: delivery=%d changed concurrently", ErrCapacityDeliveryState, reservation.DeliveryID)
	}

	updated, err := scanCapacityReservation(tx.QueryRowContext(ctx, `
		UPDATE intake_reservations
		SET status='cancelled',version=version+1,cancelled_by=$1,cancel_request_key=$2,
			cancel_expected_version=$3,cancelled_at=$4,updated_at=$4
		WHERE id=$5 AND plant_id=$6 AND version=$3 AND status='reserved'
		RETURNING `+capacityReservationColumns,
		actor.UserID, in.RequestKey, in.ExpectedVersion, now, reservation.ID, actor.PlantID))
	if postgresConstraint(err, "intake_reservations_actor_cancel_request_uidx", "23505") {
		return CapacityReservation{}, false, fmt.Errorf("%w: actor=%d request_key=%q", ErrCancelIdempotencyConflict, actor.UserID, in.RequestKey)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: reservation=%d", ErrCapacityReservationVersion, reservation.ID)
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "cancel intake reservation", err)
	}

	var resultingWindowReserved, resultingDailyReserved int64
	err = tx.QueryRowContext(ctx, `
		UPDATE intake_capacity_windows
		SET reserved_grams=reserved_grams-$1,version=version+1,updated_at=$2
		WHERE id=$3 AND plant_id=$4 AND reserved_grams>=$1
		RETURNING reserved_grams`, reservation.ReservedGrams, now, window.ID, actor.PlantID).Scan(&resultingWindowReserved)
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: window=%d reservation=%d", ErrCapacityInvariant, window.ID, reservation.ID)
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "release intake window capacity", err)
	}
	err = tx.QueryRowContext(ctx, `
		UPDATE intake_contract_daily_capacity
		SET reserved_grams=reserved_grams-$1,version=version+1,updated_at=$2
		WHERE plant_id=$3 AND contract_id=$4 AND service_date=$5 AND reserved_grams>=$1
		RETURNING reserved_grams`, reservation.ReservedGrams, now, actor.PlantID, reservation.ContractID, reservation.ServiceDate).Scan(&resultingDailyReserved)
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, false, fmt.Errorf("%w: contract=%d reservation=%d", ErrCapacityInvariant, reservation.ContractID, reservation.ID)
	}
	if err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "release contract daily capacity", err)
	}
	if err := appendCapacityAudit(ctx, tx, in.RequestID, "intake_reservation", reservation.ID, cancelAuditAction, actor, map[string]any{
		"delivery_id":       reservation.DeliveryID,
		"service_date":      formatServiceDate(reservation.ServiceDate),
		"released_grams":    reservation.ReservedGrams,
		"window_reserved":   resultingWindowReserved,
		"contract_reserved": resultingDailyReserved,
		"previous_version":  reservation.Version,
		"resulting_version": updated.Version,
	}); err != nil {
		return CapacityReservation{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return CapacityReservation{}, false, capacityDatabaseError(ctx, "commit intake cancellation", err)
	}
	return updated, false, nil
}

func (r PostgresCapacityRepository) Reservation(ctx context.Context, actor Actor, id int64) (CapacityReservation, error) {
	if r.DB == nil {
		return CapacityReservation{}, ErrCapacityRepositoryUnavailable
	}
	if err := verifyCapacityActor(ctx, r.DB, actor); err != nil {
		return CapacityReservation{}, err
	}
	query := `SELECT ` + capacityReservationColumns + ` FROM intake_reservations
		WHERE id=$1 AND plant_id=$2`
	args := []any{id, actor.PlantID}
	if actor.Role == CapacityRoleOperator {
		query += ` AND owner_id=$3`
		args = append(args, actor.UserID)
	}
	reservation, err := scanCapacityReservation(r.DB.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityReservation{}, fmt.Errorf("%w: id=%d", ErrCapacityReservationNotFound, id)
	}
	if err != nil {
		return CapacityReservation{}, capacityDatabaseError(ctx, "query intake reservation", err)
	}
	return reservation, nil
}

func (r PostgresCapacityRepository) Window(ctx context.Context, actor Actor, id int64) (CapacityWindow, error) {
	if r.DB == nil {
		return CapacityWindow{}, ErrCapacityRepositoryUnavailable
	}
	if err := verifyCapacityActor(ctx, r.DB, actor); err != nil {
		return CapacityWindow{}, err
	}
	window, err := scanCapacityWindow(r.DB.QueryRowContext(ctx, `
		SELECT `+capacityWindowColumns+` FROM intake_capacity_windows WHERE id=$1 AND plant_id=$2`, id, actor.PlantID))
	if errors.Is(err, sql.ErrNoRows) {
		return CapacityWindow{}, fmt.Errorf("%w: id=%d", ErrCapacityWindowNotFound, id)
	}
	if err != nil {
		return CapacityWindow{}, capacityDatabaseError(ctx, "query intake capacity window", err)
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
		return nil, capacityDatabaseError(ctx, "begin intake capacity transaction", err)
	}
	return tx, nil
}

type lockedContract struct {
	ID            int64
	PlantID       int64
	MaxDailyGrams int64
	Active        bool
}

type lockedDailyCapacity struct {
	LimitGrams    int64
	ReservedGrams int64
	Version       int64
}

func lockCapacityActor(ctx context.Context, tx *sql.Tx, actor Actor, allowed ...CapacityRole) (string, error) {
	if err := actor.validate(allowed...); err != nil {
		return "", err
	}
	var plantID int64
	var role CapacityRole
	var active bool
	var timezone string
	err := tx.QueryRowContext(ctx, `
		SELECT u.plant_id,u.role,u.active,p.timezone
		FROM users u JOIN plants p ON p.id=u.plant_id
		WHERE u.id=$1 FOR UPDATE OF u`, actor.UserID).Scan(&plantID, &role, &active, &timezone)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: id=%d", ErrCapacityActorNotFound, actor.UserID)
	}
	if err != nil {
		return "", capacityDatabaseError(ctx, "lock intake actor", err)
	}
	if !active || plantID != actor.PlantID || role != actor.Role {
		return "", fmt.Errorf("%w: actor=%d", ErrCapacityActorNotEligible, actor.UserID)
	}
	return timezone, nil
}

func verifyCapacityActor(ctx context.Context, db *sql.DB, actor Actor) error {
	if err := actor.validate(CapacityRoleOperator, CapacityRoleCompliance, CapacityRoleAdmin); err != nil {
		return err
	}
	var plantID int64
	var role CapacityRole
	var active bool
	err := db.QueryRowContext(ctx, `SELECT plant_id,role,active FROM users WHERE id=$1`, actor.UserID).Scan(&plantID, &role, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: id=%d", ErrCapacityActorNotFound, actor.UserID)
	}
	if err != nil {
		return capacityDatabaseError(ctx, "verify intake actor", err)
	}
	if !active || plantID != actor.PlantID || role != actor.Role {
		return fmt.Errorf("%w: actor=%d", ErrCapacityActorNotEligible, actor.UserID)
	}
	return nil
}

func lockCapacityContract(ctx context.Context, tx *sql.Tx, id int64) (lockedContract, error) {
	var contract lockedContract
	err := tx.QueryRowContext(ctx, `SELECT id,plant_id,max_daily_grams,active FROM waste_contracts WHERE id=$1 FOR UPDATE`, id).Scan(
		&contract.ID, &contract.PlantID, &contract.MaxDailyGrams, &contract.Active,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return lockedContract{}, fmt.Errorf("%w: id=%d", ErrCapacityContractNotFound, id)
	}
	if err != nil {
		return lockedContract{}, capacityDatabaseError(ctx, "lock waste contract", err)
	}
	return contract, nil
}

func lockDailyCapacity(ctx context.Context, tx *sql.Tx, plantID int64, contract lockedContract, serviceDate time.Time) (lockedDailyCapacity, error) {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO intake_contract_daily_capacity(plant_id,contract_id,service_date,limit_grams,reserved_grams,version)
		VALUES($1,$2,$3,$4,0,1) ON CONFLICT (plant_id,contract_id,service_date) DO NOTHING`,
		plantID, contract.ID, serviceDate, contract.MaxDailyGrams)
	if err != nil {
		return lockedDailyCapacity{}, capacityDatabaseError(ctx, "initialize contract daily capacity", err)
	}
	return lockExistingDailyCapacity(ctx, tx, plantID, contract.ID, serviceDate)
}

func lockExistingDailyCapacity(ctx context.Context, tx *sql.Tx, plantID, contractID int64, serviceDate time.Time) (lockedDailyCapacity, error) {
	var ledger lockedDailyCapacity
	err := tx.QueryRowContext(ctx, `
		SELECT limit_grams,reserved_grams,version FROM intake_contract_daily_capacity
		WHERE plant_id=$1 AND contract_id=$2 AND service_date=$3 FOR UPDATE`,
		plantID, contractID, serviceDate).Scan(&ledger.LimitGrams, &ledger.ReservedGrams, &ledger.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return lockedDailyCapacity{}, fmt.Errorf("%w: missing daily ledger contract=%d service_date=%s", ErrCapacityInvariant, contractID, formatServiceDate(serviceDate))
	}
	if err != nil {
		return lockedDailyCapacity{}, capacityDatabaseError(ctx, "lock contract daily capacity", err)
	}
	return ledger, nil
}

func databaseClock(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return time.Time{}, capacityDatabaseError(ctx, "read database clock", err)
	}
	return now.UTC(), nil
}

func appendCapacityAudit(ctx context.Context, tx *sql.Tx, requestID, objectType string, objectID int64, action string, actor Actor, details map[string]any) error {
	actorID := actor.UserID
	service := audit.Service{Repository: audit.Repository{DB: nil}}
	if err := service.SuccessTx(ctx, tx, requestID, objectType, strconv.FormatInt(objectID, 10), action, &actorID, details); err != nil {
		return capacityDatabaseError(ctx, "record intake capacity audit", err)
	}
	return nil
}

const capacityWindowColumns = `
	id,plant_id,created_by,starts_at,ends_at,service_date,service_timezone,
	capacity_grams,reserved_grams,status,version,created_at,updated_at`

const capacityReservationColumns = `
	id,plant_id,window_id,contract_id,delivery_id,owner_id,service_date,request_key,
	external_ref,reserved_grams,status,version,cancelled_by,cancel_request_key,
	cancel_expected_version,created_at,updated_at,cancelled_at`

const capacityReservationByRequestSQL = `SELECT ` + capacityReservationColumns + `
	FROM intake_reservations WHERE owner_id=$1 AND request_key=$2 FOR UPDATE`

const capacityReservationByRequestLookupSQL = `SELECT ` + capacityReservationColumns + `
	FROM intake_reservations WHERE owner_id=$1 AND request_key=$2`

const capacityReservationForUpdateSQL = `SELECT ` + capacityReservationColumns + `
	FROM intake_reservations WHERE id=$1 FOR UPDATE`

const capacityWindowForUpdateSQL = `SELECT ` + capacityWindowColumns + `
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
		&window.ServiceDate,
		&window.ServiceTimezone,
		&window.CapacityGrams,
		&window.ReservedGrams,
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
		&reservation.PlantID,
		&reservation.WindowID,
		&reservation.ContractID,
		&reservation.DeliveryID,
		&reservation.OwnerID,
		&reservation.ServiceDate,
		&reservation.RequestKey,
		&reservation.ExternalRef,
		&reservation.ReservedGrams,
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

func sameScheduleRequest(reservation CapacityReservation, actor Actor, in ScheduleCapacityInput) bool {
	return reservation.PlantID == actor.PlantID &&
		reservation.WindowID == in.WindowID &&
		reservation.ContractID == in.ContractID &&
		reservation.OwnerID == actor.UserID &&
		reservation.RequestKey == in.RequestKey &&
		reservation.ExternalRef == in.ExternalRef &&
		reservation.ReservedGrams == in.Grams
}

func sameCancellationRequest(reservation CapacityReservation, actor Actor, in CancelCapacityInput) bool {
	return reservation.CancelledBy != nil && *reservation.CancelledBy == actor.UserID &&
		reservation.CancelRequestKey != nil && *reservation.CancelRequestKey == in.RequestKey &&
		reservation.CancelExpectedVersion != nil && *reservation.CancelExpectedVersion == in.ExpectedVersion
}

func sameServiceDate(left, right time.Time) bool {
	ly, lm, ld := left.Date()
	ry, rm, rd := right.Date()
	return ly == ry && lm == rm && ld == rd
}

func formatServiceDate(value time.Time) string {
	return value.Format("2006-01-02")
}

func postgresConstraint(err error, constraint string, codes ...string) bool {
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) || pqErr.Constraint != constraint {
		return false
	}
	for _, code := range codes {
		if string(pqErr.Code) == code {
			return true
		}
	}
	return false
}

func capacityDatabaseError(ctx context.Context, operation string, err error) error {
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("%s: %w", operation, ctxErr)
	}
	return fmt.Errorf("%s: %w", operation, err)
}
