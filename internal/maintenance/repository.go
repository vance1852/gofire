package maintenance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/lib/pq"
	"github.com/vance1852/gofire/internal/audit"
)

type Repository struct {
	DB *sql.DB
}

func (r Repository) RegisterAsset(ctx context.Context, actor Actor, code, description, requestID string) (Asset, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return Asset{}, err
	}
	defer tx.Rollback()
	if err = lockActor(ctx, tx, actor, false); err != nil {
		return Asset{}, err
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return Asset{}, err
	}
	var asset Asset
	err = tx.QueryRowContext(ctx, `
		INSERT INTO maintenance_assets(plant_id,code,description,created_at,updated_at)
		VALUES($1,$2,$3,$4,$4)
		RETURNING id,plant_id,code,description,active,version,created_at,updated_at`,
		actor.PlantID, code, description, now).Scan(
		&asset.ID, &asset.PlantID, &asset.Code, &asset.Description, &asset.Active,
		&asset.Version, &asset.CreatedAt, &asset.UpdatedAt,
	)
	if postgresConstraint(err, "maintenance_assets_plant_id_code_key", "23505") {
		return Asset{}, fmt.Errorf("%w: asset %q already exists", ErrInvalidInput, code)
	}
	if err != nil {
		return Asset{}, databaseError(ctx, "insert maintenance asset", err)
	}
	if err = appendAudit(ctx, tx, requestID, "maintenance_asset", strconv.FormatInt(asset.ID, 10), "maintenance.asset.register", actor, map[string]any{
		"asset_code": code,
	}); err != nil {
		return Asset{}, err
	}
	if err = tx.Commit(); err != nil {
		return Asset{}, databaseError(ctx, "commit maintenance asset", err)
	}
	return asset, nil
}

func (r Repository) ConfigureTechnician(ctx context.Context, actor Actor, technicianID int64, active bool, maxActive int, requestID string) error {
	tx, err := r.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockActor(ctx, tx, actor, true); err != nil {
		return err
	}
	var plantID int64
	var role ActorRole
	var userActive bool
	err = tx.QueryRowContext(ctx, `SELECT plant_id,role,active FROM users WHERE id=$1 FOR UPDATE`, technicianID).Scan(&plantID, &role, &userActive)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: technician user %d", ErrTechnicianUnavailable, technicianID)
	}
	if err != nil {
		return databaseError(ctx, "lock maintenance technician user", err)
	}
	if plantID != actor.PlantID || role != RoleMaintenance || !userActive {
		return fmt.Errorf("%w: technician %d is not an active maintenance user in this plant", ErrTechnicianUnavailable, technicianID)
	}
	if !active {
		var activeOrders int
		if err = tx.QueryRowContext(ctx, `
			SELECT count(*) FROM maintenance_work_orders
			WHERE plant_id=$1 AND owner_id=$2 AND status IN ('assigned','in_progress','blocked')`,
			actor.PlantID, technicianID).Scan(&activeOrders); err != nil {
			return databaseError(ctx, "count technician work orders", err)
		}
		if activeOrders != 0 {
			return fmt.Errorf("%w: technician %d owns %d active work orders", ErrTechnicianUnavailable, technicianID, activeOrders)
		}
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO maintenance_technicians(user_id,plant_id,active,max_active_orders,created_at,updated_at)
		VALUES($1,$2,$3,$4,$5,$5)
		ON CONFLICT (user_id) DO UPDATE
		SET active=EXCLUDED.active,max_active_orders=EXCLUDED.max_active_orders,
			version=maintenance_technicians.version+1,updated_at=EXCLUDED.updated_at
		WHERE maintenance_technicians.plant_id=EXCLUDED.plant_id`,
		technicianID, actor.PlantID, active, maxActive, now)
	if err != nil {
		return databaseError(ctx, "upsert maintenance technician", err)
	}
	if err = appendAudit(ctx, tx, requestID, "maintenance_technician", strconv.FormatInt(technicianID, 10), "maintenance.technician.configure", actor, map[string]any{
		"active": active, "max_active_orders": maxActive,
	}); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return databaseError(ctx, "commit maintenance technician", err)
	}
	return nil
}

func (r Repository) SetPartStock(ctx context.Context, actor Actor, partCode string, onHand, expectedVersion int64, requestID string) error {
	tx, err := r.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockActor(ctx, tx, actor, false); err != nil {
		return err
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return err
	}
	if expectedVersion == 0 {
		result, insertErr := tx.ExecContext(ctx, `
			INSERT INTO maintenance_parts_inventory(plant_id,part_code,on_hand,reserved,version,updated_at)
			VALUES($1,$2,$3,0,1,$4) ON CONFLICT (plant_id,part_code) DO NOTHING`,
			actor.PlantID, partCode, onHand, now)
		if insertErr != nil {
			return databaseError(ctx, "insert maintenance part stock", insertErr)
		}
		if err = requireOneRow(result, ErrPartStockVersion); err != nil {
			return fmt.Errorf("part stock creation conflict: %w", err)
		}
	} else {
		result, updateErr := tx.ExecContext(ctx, `
			UPDATE maintenance_parts_inventory
			SET on_hand=$1,version=version+1,updated_at=$2
			WHERE plant_id=$3 AND part_code=$4 AND version=$5 AND reserved<=$1`,
			onHand, now, actor.PlantID, partCode, expectedVersion)
		if updateErr != nil {
			return databaseError(ctx, "update maintenance part stock", updateErr)
		}
		if err = requireOneRow(result, ErrPartStockVersion); err != nil {
			return fmt.Errorf("part stock update conflict: %w", err)
		}
	}
	if err = appendAudit(ctx, tx, requestID, "maintenance_part", partCode, "maintenance.part.stock_set", actor, map[string]any{
		"on_hand": onHand, "previous_version": expectedVersion,
	}); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return databaseError(ctx, "commit maintenance part stock", err)
	}
	return nil
}

func (r Repository) Create(ctx context.Context, actor Actor, input CreateWorkOrderInput) (WorkOrder, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return WorkOrder{}, err
	}
	defer tx.Rollback()
	if err = lockActor(ctx, tx, actor, false); err != nil {
		return WorkOrder{}, err
	}
	var assetActive bool
	err = tx.QueryRowContext(ctx, `SELECT active FROM maintenance_assets WHERE plant_id=$1 AND code=$2 FOR UPDATE`, actor.PlantID, input.AssetCode).Scan(&assetActive)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, fmt.Errorf("%w: %s", ErrAssetNotFound, input.AssetCode)
	}
	if err != nil {
		return WorkOrder{}, databaseError(ctx, "lock maintenance asset", err)
	}
	if !assetActive {
		return WorkOrder{}, fmt.Errorf("%w: %s", ErrAssetInactive, input.AssetCode)
	}
	for _, part := range input.Parts {
		var exists bool
		if err = tx.QueryRowContext(ctx, `SELECT true FROM maintenance_parts_inventory WHERE plant_id=$1 AND part_code=$2 FOR UPDATE`, actor.PlantID, part.Code).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
			return WorkOrder{}, fmt.Errorf("%w: part %s is not stocked", ErrPartsUnavailable, part.Code)
		} else if err != nil {
			return WorkOrder{}, databaseError(ctx, "lock maintenance part", err)
		}
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return WorkOrder{}, err
	}
	if input.DueAt != nil && !input.DueAt.After(now) {
		return WorkOrder{}, fmt.Errorf("%w: due time must be after the database clock", ErrInvalidInput)
	}
	order, err := scanWorkOrder(tx.QueryRowContext(ctx, `
		INSERT INTO maintenance_work_orders(
			plant_id,asset_code,priority,status,due_at,created_at,updated_at)
		VALUES($1,$2,$3,'open',$4,$5,$5)
		RETURNING `+workOrderColumns,
		actor.PlantID, input.AssetCode, input.Priority, input.DueAt, now))
	if err != nil {
		return WorkOrder{}, databaseError(ctx, "insert maintenance work order", err)
	}
	for _, check := range input.Checks {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO maintenance_work_order_checks(work_order_id,plant_id,check_key,required)
			VALUES($1,$2,$3,$4)`, order.ID, actor.PlantID, check.Key, check.Required); err != nil {
			return WorkOrder{}, databaseError(ctx, "insert maintenance check", err)
		}
	}
	for _, part := range input.Parts {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO maintenance_work_order_parts(work_order_id,plant_id,part_code,required_quantity)
			VALUES($1,$2,$3,$4)`, order.ID, actor.PlantID, part.Code, part.Quantity); err != nil {
			return WorkOrder{}, databaseError(ctx, "insert maintenance part requirement", err)
		}
	}
	if input.DueAt != nil {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO maintenance_escalation_jobs(plant_id,work_order_id,status,available_at,created_at,updated_at)
			VALUES($1,$2,'queued',$3,$4,$4)`, actor.PlantID, order.ID, input.DueAt, now); err != nil {
			return WorkOrder{}, databaseError(ctx, "schedule maintenance escalation", err)
		}
	}
	if err = appendWorkOrderEvent(ctx, tx, order, actor, input.RequestID, "create", Open, Open, now, map[string]any{
		"asset_code": input.AssetCode, "priority": input.Priority,
	}); err != nil {
		return WorkOrder{}, err
	}
	if err = appendAudit(ctx, tx, input.RequestID, "maintenance_work_order", strconv.FormatInt(order.ID, 10), "maintenance.work_order.create", actor, map[string]any{
		"asset_code": input.AssetCode, "priority": input.Priority,
	}); err != nil {
		return WorkOrder{}, err
	}
	if err = tx.Commit(); err != nil {
		return WorkOrder{}, databaseError(ctx, "commit maintenance work order", err)
	}
	return order, nil
}

func (r Repository) Assign(ctx context.Context, actor Actor, input AssignWorkOrderInput) (WorkOrder, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return WorkOrder{}, err
	}
	defer tx.Rollback()
	if err = lockActor(ctx, tx, actor, false); err != nil {
		return WorkOrder{}, err
	}
	order, err := lockWorkOrder(ctx, tx, actor.PlantID, input.WorkOrderID)
	if err != nil {
		return WorkOrder{}, err
	}
	if order.Version != input.ExpectedVersion {
		return WorkOrder{}, versionError(order, input.ExpectedVersion)
	}
	if order.Status != Open {
		return WorkOrder{}, fmt.Errorf("%w: cannot assign from %s", ErrWorkOrderState, order.Status)
	}
	var technicianPlant int64
	var technicianRole ActorRole
	var userActive, technicianActive bool
	var maxActive int
	err = tx.QueryRowContext(ctx, `
		SELECT t.plant_id,u.role,u.active,t.active,t.max_active_orders
		FROM maintenance_technicians t JOIN users u ON u.id=t.user_id AND u.plant_id=t.plant_id
		WHERE t.user_id=$1 FOR UPDATE OF t,u`, input.TechnicianID).Scan(
		&technicianPlant, &technicianRole, &userActive, &technicianActive, &maxActive,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, fmt.Errorf("%w: technician %d is not configured", ErrTechnicianUnavailable, input.TechnicianID)
	}
	if err != nil {
		return WorkOrder{}, databaseError(ctx, "lock maintenance technician", err)
	}
	if technicianPlant != actor.PlantID || technicianRole != RoleMaintenance || !userActive || !technicianActive {
		return WorkOrder{}, fmt.Errorf("%w: technician %d", ErrTechnicianUnavailable, input.TechnicianID)
	}
	var activeOrders int
	if err = tx.QueryRowContext(ctx, `
		SELECT count(*) FROM maintenance_work_orders
		WHERE plant_id=$1 AND owner_id=$2 AND status IN ('assigned','in_progress','blocked')`,
		actor.PlantID, input.TechnicianID).Scan(&activeOrders); err != nil {
		return WorkOrder{}, databaseError(ctx, "count active technician work orders", err)
	}
	if activeOrders >= maxActive {
		return WorkOrder{}, fmt.Errorf("%w: technician %d reached %d active work orders", ErrTechnicianUnavailable, input.TechnicianID, maxActive)
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return WorkOrder{}, err
	}
	updated, err := scanWorkOrder(tx.QueryRowContext(ctx, `
		UPDATE maintenance_work_orders
		SET owner_id=$1,status='assigned',version=version+1,updated_at=$2
		WHERE id=$3 AND plant_id=$4 AND version=$5 AND status='open'
		RETURNING `+workOrderColumns,
		input.TechnicianID, now, order.ID, actor.PlantID, order.Version))
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, versionError(order, input.ExpectedVersion)
	}
	if err != nil {
		return WorkOrder{}, databaseError(ctx, "assign maintenance work order", err)
	}
	if err = appendWorkOrderEvent(ctx, tx, updated, actor, input.RequestID, "assign", Open, Assigned, now, map[string]any{
		"technician_id": input.TechnicianID, "previous_version": order.Version,
	}); err != nil {
		return WorkOrder{}, err
	}
	if err = appendWorkOrderAudit(ctx, tx, input.RequestID, "maintenance.work_order.assign", actor, updated, map[string]any{
		"technician_id": input.TechnicianID, "previous_version": order.Version,
	}); err != nil {
		return WorkOrder{}, err
	}
	if err = tx.Commit(); err != nil {
		return WorkOrder{}, databaseError(ctx, "commit maintenance assignment", err)
	}
	return updated, nil
}

func (r Repository) Start(ctx context.Context, actor Actor, input MoveWorkOrderInput) (WorkOrder, error) {
	return r.changeState(ctx, actor, input, Assigned, InProgress, "start", func(ctx context.Context, tx *sql.Tx, order WorkOrder, now time.Time) error {
		if err := requireOwner(order, actor); err != nil {
			return err
		}
		return reserveRequiredParts(ctx, tx, order, now)
	})
}

func (r Repository) Block(ctx context.Context, actor Actor, input MoveWorkOrderInput) (WorkOrder, error) {
	return r.changeState(ctx, actor, input, InProgress, Blocked, "block", func(_ context.Context, _ *sql.Tx, order WorkOrder, _ time.Time) error {
		return requireOwner(order, actor)
	})
}

func (r Repository) Resume(ctx context.Context, actor Actor, input MoveWorkOrderInput) (WorkOrder, error) {
	return r.changeState(ctx, actor, input, Blocked, InProgress, "resume", func(ctx context.Context, tx *sql.Tx, order WorkOrder, _ time.Time) error {
		if err := requireOwner(order, actor); err != nil {
			return err
		}
		var failedRequired int
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FROM maintenance_work_order_checks
			WHERE work_order_id=$1 AND required AND passed=false`, order.ID).Scan(&failedRequired); err != nil {
			return databaseError(ctx, "count failed maintenance checks", err)
		}
		if failedRequired != 0 {
			return fmt.Errorf("%w: %d required checks still fail", ErrChecksIncomplete, failedRequired)
		}
		return nil
	})
}

func (r Repository) Complete(ctx context.Context, actor Actor, input MoveWorkOrderInput) (WorkOrder, error) {
	return r.changeState(ctx, actor, input, InProgress, Completed, "complete", func(ctx context.Context, tx *sql.Tx, order WorkOrder, now time.Time) error {
		if err := requireOwner(order, actor); err != nil {
			return err
		}
		var incomplete int
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FROM maintenance_work_order_checks
			WHERE work_order_id=$1 AND required AND passed IS DISTINCT FROM true`, order.ID).Scan(&incomplete); err != nil {
			return databaseError(ctx, "count incomplete maintenance checks", err)
		}
		if incomplete != 0 {
			return fmt.Errorf("%w: %d required checks remain", ErrChecksIncomplete, incomplete)
		}
		return consumeRequiredParts(ctx, tx, order, now)
	})
}

func (r Repository) Cancel(ctx context.Context, actor Actor, input MoveWorkOrderInput) (WorkOrder, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return WorkOrder{}, err
	}
	defer tx.Rollback()
	if err = lockActor(ctx, tx, actor, false); err != nil {
		return WorkOrder{}, err
	}
	order, err := lockWorkOrder(ctx, tx, actor.PlantID, input.WorkOrderID)
	if err != nil {
		return WorkOrder{}, err
	}
	if order.Version != input.ExpectedVersion {
		return WorkOrder{}, versionError(order, input.ExpectedVersion)
	}
	if order.Status == Completed || order.Status == Cancelled {
		return WorkOrder{}, fmt.Errorf("%w: cannot cancel from %s", ErrWorkOrderState, order.Status)
	}
	if order.Status != Open && actor.Role != RoleAdmin {
		if err = requireOwner(order, actor); err != nil {
			return WorkOrder{}, err
		}
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return WorkOrder{}, err
	}
	if err = releaseRequiredParts(ctx, tx, order, now); err != nil {
		return WorkOrder{}, err
	}
	updated, err := scanWorkOrder(tx.QueryRowContext(ctx, `
		UPDATE maintenance_work_orders
		SET status='cancelled',cancelled_at=$1,blocked_reason=NULL,version=version+1,updated_at=$1
		WHERE id=$2 AND plant_id=$3 AND version=$4
		RETURNING `+workOrderColumns, now, order.ID, actor.PlantID, order.Version))
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, versionError(order, input.ExpectedVersion)
	}
	if err != nil {
		return WorkOrder{}, databaseError(ctx, "cancel maintenance work order", err)
	}
	if err = cancelEscalation(ctx, tx, order.ID, now); err != nil {
		return WorkOrder{}, err
	}
	if err = appendWorkOrderEvent(ctx, tx, updated, actor, input.RequestID, "cancel", order.Status, Cancelled, now, map[string]any{
		"reason": input.Reason, "previous_version": order.Version,
	}); err != nil {
		return WorkOrder{}, err
	}
	if err = appendWorkOrderAudit(ctx, tx, input.RequestID, "maintenance.work_order.cancel", actor, updated, map[string]any{
		"reason": input.Reason, "previous_status": order.Status,
	}); err != nil {
		return WorkOrder{}, err
	}
	if err = tx.Commit(); err != nil {
		return WorkOrder{}, databaseError(ctx, "commit maintenance cancellation", err)
	}
	return updated, nil
}

func (r Repository) RecordCheck(ctx context.Context, actor Actor, input RecordCheckInput) (WorkOrder, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return WorkOrder{}, err
	}
	defer tx.Rollback()
	if err = lockActor(ctx, tx, actor, false); err != nil {
		return WorkOrder{}, err
	}
	order, err := lockWorkOrder(ctx, tx, actor.PlantID, input.WorkOrderID)
	if err != nil {
		return WorkOrder{}, err
	}
	if order.Version != input.ExpectedVersion {
		return WorkOrder{}, versionError(order, input.ExpectedVersion)
	}
	if order.Status != InProgress && order.Status != Blocked {
		return WorkOrder{}, fmt.Errorf("%w: cannot inspect from %s", ErrWorkOrderState, order.Status)
	}
	if err = requireOwner(order, actor); err != nil {
		return WorkOrder{}, err
	}
	var checkID, checkVersion int64
	err = tx.QueryRowContext(ctx, `
		SELECT id,version FROM maintenance_work_order_checks
		WHERE work_order_id=$1 AND plant_id=$2 AND check_key=$3 FOR UPDATE`,
		order.ID, actor.PlantID, input.CheckKey).Scan(&checkID, &checkVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, fmt.Errorf("%w: %s", ErrCheckNotFound, input.CheckKey)
	}
	if err != nil {
		return WorkOrder{}, databaseError(ctx, "lock maintenance check", err)
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return WorkOrder{}, err
	}
	if _, err = tx.ExecContext(ctx, `
		UPDATE maintenance_work_order_checks
		SET passed=$1,finding=NULLIF($2,''),inspected_by=$3,inspected_at=$4,version=version+1
		WHERE id=$5 AND version=$6`, input.Passed, input.Finding, actor.UserID, now, checkID, checkVersion); err != nil {
		return WorkOrder{}, databaseError(ctx, "update maintenance check", err)
	}
	nextStatus := order.Status
	var blockedReason any
	if !input.Passed {
		nextStatus = Blocked
		blockedReason = input.Finding
	} else if order.BlockedReason != nil {
		blockedReason = *order.BlockedReason
	}
	updated, err := scanWorkOrder(tx.QueryRowContext(ctx, `
		UPDATE maintenance_work_orders
		SET status=$1,blocked_reason=$2,version=version+1,updated_at=$3
		WHERE id=$4 AND plant_id=$5 AND version=$6
		RETURNING `+workOrderColumns,
		nextStatus, blockedReason, now, order.ID, actor.PlantID, order.Version))
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, versionError(order, input.ExpectedVersion)
	}
	if err != nil {
		return WorkOrder{}, databaseError(ctx, "advance maintenance inspection", err)
	}
	action := "check_passed"
	if !input.Passed {
		action = "check_failed"
	}
	if err = appendWorkOrderEvent(ctx, tx, updated, actor, input.RequestID, action, order.Status, nextStatus, now, map[string]any{
		"check_key": input.CheckKey, "passed": input.Passed, "finding": input.Finding,
	}); err != nil {
		return WorkOrder{}, err
	}
	if err = appendWorkOrderAudit(ctx, tx, input.RequestID, "maintenance.work_order."+action, actor, updated, map[string]any{
		"check_key": input.CheckKey, "passed": input.Passed,
	}); err != nil {
		return WorkOrder{}, err
	}
	if err = tx.Commit(); err != nil {
		return WorkOrder{}, databaseError(ctx, "commit maintenance inspection", err)
	}
	return updated, nil
}

func (r Repository) WorkOrder(ctx context.Context, actor Actor, id int64) (WorkOrder, error) {
	if r.DB == nil {
		return WorkOrder{}, ErrRepositoryUnavailable
	}
	if err := verifyActor(ctx, r.DB, actor); err != nil {
		return WorkOrder{}, err
	}
	order, err := scanWorkOrder(r.DB.QueryRowContext(ctx, `
		SELECT `+workOrderColumns+` FROM maintenance_work_orders WHERE id=$1 AND plant_id=$2`, id, actor.PlantID))
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, fmt.Errorf("%w: %d", ErrWorkOrderNotFound, id)
	}
	if err != nil {
		return WorkOrder{}, databaseError(ctx, "query maintenance work order", err)
	}
	return order, nil
}

func (r Repository) changeState(ctx context.Context, actor Actor, input MoveWorkOrderInput, from, to Status, action string, before func(context.Context, *sql.Tx, WorkOrder, time.Time) error) (WorkOrder, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return WorkOrder{}, err
	}
	defer tx.Rollback()
	if err = lockActor(ctx, tx, actor, false); err != nil {
		return WorkOrder{}, err
	}
	order, err := lockWorkOrder(ctx, tx, actor.PlantID, input.WorkOrderID)
	if err != nil {
		return WorkOrder{}, err
	}
	if order.Version != input.ExpectedVersion {
		return WorkOrder{}, versionError(order, input.ExpectedVersion)
	}
	if order.Status != from {
		return WorkOrder{}, fmt.Errorf("%w: %s requires %s, found %s", ErrWorkOrderState, action, from, order.Status)
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return WorkOrder{}, err
	}
	if err = before(ctx, tx, order, now); err != nil {
		return WorkOrder{}, err
	}
	blockedReason := any(nil)
	if to == Blocked {
		blockedReason = input.Reason
	}
	completedAt := any(nil)
	if to == Completed {
		completedAt = now
	}
	updated, err := scanWorkOrder(tx.QueryRowContext(ctx, `
		UPDATE maintenance_work_orders
		SET status=$1,blocked_reason=$2,completed_at=$3,version=version+1,updated_at=$4
		WHERE id=$5 AND plant_id=$6 AND version=$7 AND status=$8
		RETURNING `+workOrderColumns,
		to, blockedReason, completedAt, now, order.ID, actor.PlantID, order.Version, from))
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, versionError(order, input.ExpectedVersion)
	}
	if err != nil {
		return WorkOrder{}, databaseError(ctx, "transition maintenance work order", err)
	}
	if to == Completed {
		if err = cancelEscalation(ctx, tx, order.ID, now); err != nil {
			return WorkOrder{}, err
		}
	}
	details := map[string]any{"previous_version": order.Version}
	if input.Reason != "" {
		details["reason"] = input.Reason
	}
	if err = appendWorkOrderEvent(ctx, tx, updated, actor, input.RequestID, action, from, to, now, details); err != nil {
		return WorkOrder{}, err
	}
	if err = appendWorkOrderAudit(ctx, tx, input.RequestID, "maintenance.work_order."+action, actor, updated, details); err != nil {
		return WorkOrder{}, err
	}
	if err = tx.Commit(); err != nil {
		return WorkOrder{}, databaseError(ctx, "commit maintenance transition", err)
	}
	return updated, nil
}

func (r Repository) begin(ctx context.Context) (*sql.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.DB == nil {
		return nil, ErrRepositoryUnavailable
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, databaseError(ctx, "begin maintenance transaction", err)
	}
	return tx, nil
}

func lockActor(ctx context.Context, tx *sql.Tx, actor Actor, adminOnly bool) error {
	if err := actor.validate(); err != nil {
		return err
	}
	var plantID int64
	var role ActorRole
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT plant_id,role,active FROM users WHERE id=$1 FOR UPDATE`, actor.UserID).Scan(&plantID, &role, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %d", ErrActorNotFound, actor.UserID)
	}
	if err != nil {
		return databaseError(ctx, "lock maintenance actor", err)
	}
	if !active || plantID != actor.PlantID || role != actor.Role || (adminOnly && role != RoleAdmin) {
		return fmt.Errorf("%w: actor %d", ErrActorForbidden, actor.UserID)
	}
	return nil
}

func verifyActor(ctx context.Context, db *sql.DB, actor Actor) error {
	if err := actor.validate(); err != nil {
		return err
	}
	var plantID int64
	var role ActorRole
	var active bool
	err := db.QueryRowContext(ctx, `SELECT plant_id,role,active FROM users WHERE id=$1`, actor.UserID).Scan(&plantID, &role, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %d", ErrActorNotFound, actor.UserID)
	}
	if err != nil {
		return databaseError(ctx, "verify maintenance actor", err)
	}
	if !active || plantID != actor.PlantID || role != actor.Role {
		return fmt.Errorf("%w: actor %d", ErrActorForbidden, actor.UserID)
	}
	return nil
}

func lockWorkOrder(ctx context.Context, tx *sql.Tx, plantID, id int64) (WorkOrder, error) {
	order, err := scanWorkOrder(tx.QueryRowContext(ctx, `
		SELECT `+workOrderColumns+` FROM maintenance_work_orders
		WHERE id=$1 AND plant_id=$2 FOR UPDATE`, id, plantID))
	if errors.Is(err, sql.ErrNoRows) {
		return WorkOrder{}, fmt.Errorf("%w: %d", ErrWorkOrderNotFound, id)
	}
	if err != nil {
		return WorkOrder{}, databaseError(ctx, "lock maintenance work order", err)
	}
	return order, nil
}

func requireOwner(order WorkOrder, actor Actor) error {
	if order.OwnerID == nil || *order.OwnerID != actor.UserID {
		return fmt.Errorf("%w: actor %d does not own work order %d", ErrOwnerMismatch, actor.UserID, order.ID)
	}
	return nil
}

type lockedPart struct {
	Code                         string
	Required, Reserved, Consumed int64
	OnHand, InventoryReserved    int64
}

func lockRequiredParts(ctx context.Context, tx *sql.Tx, order WorkOrder) ([]lockedPart, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT requirement.part_code,requirement.required_quantity,requirement.reserved_quantity,
			requirement.consumed_quantity,inventory.on_hand,inventory.reserved
		FROM maintenance_work_order_parts requirement
		JOIN maintenance_parts_inventory inventory
		  ON inventory.plant_id=requirement.plant_id AND inventory.part_code=requirement.part_code
		WHERE requirement.work_order_id=$1 AND requirement.plant_id=$2
		ORDER BY requirement.part_code
		FOR UPDATE OF requirement,inventory`, order.ID, order.PlantID)
	if err != nil {
		return nil, databaseError(ctx, "lock maintenance parts", err)
	}
	defer rows.Close()
	parts := make([]lockedPart, 0)
	for rows.Next() {
		var part lockedPart
		if err = rows.Scan(&part.Code, &part.Required, &part.Reserved, &part.Consumed, &part.OnHand, &part.InventoryReserved); err != nil {
			return nil, databaseError(ctx, "scan maintenance part", err)
		}
		parts = append(parts, part)
	}
	if err = rows.Err(); err != nil {
		return nil, databaseError(ctx, "iterate maintenance parts", err)
	}
	return parts, nil
}

func reserveRequiredParts(ctx context.Context, tx *sql.Tx, order WorkOrder, now time.Time) error {
	parts, err := lockRequiredParts(ctx, tx, order)
	if err != nil {
		return err
	}
	for _, part := range parts {
		if part.Reserved != 0 || part.Consumed != 0 {
			return fmt.Errorf("%w: part %s has an unexpected reservation state", ErrPartsUnavailable, part.Code)
		}
		if part.OnHand-part.InventoryReserved < part.Required {
			return fmt.Errorf("%w: part %s requires %d, available %d", ErrPartsUnavailable, part.Code, part.Required, part.OnHand-part.InventoryReserved)
		}
	}
	for _, part := range parts {
		if _, err = tx.ExecContext(ctx, `
			UPDATE maintenance_parts_inventory
			SET reserved=reserved+$1,version=version+1,updated_at=$2
			WHERE plant_id=$3 AND part_code=$4`, part.Required, now, order.PlantID, part.Code); err != nil {
			return databaseError(ctx, "reserve maintenance inventory", err)
		}
		if _, err = tx.ExecContext(ctx, `
			UPDATE maintenance_work_order_parts SET reserved_quantity=$1
			WHERE work_order_id=$2 AND part_code=$3`, part.Required, order.ID, part.Code); err != nil {
			return databaseError(ctx, "record maintenance part reservation", err)
		}
	}
	return nil
}

func consumeRequiredParts(ctx context.Context, tx *sql.Tx, order WorkOrder, now time.Time) error {
	parts, err := lockRequiredParts(ctx, tx, order)
	if err != nil {
		return err
	}
	for _, part := range parts {
		if part.Reserved != part.Required || part.Consumed != 0 || part.InventoryReserved < part.Required || part.OnHand < part.Required {
			return fmt.Errorf("%w: part %s reservation is incomplete", ErrPartsUnavailable, part.Code)
		}
	}
	for _, part := range parts {
		if _, err = tx.ExecContext(ctx, `
			UPDATE maintenance_parts_inventory
			SET on_hand=on_hand-$1,reserved=reserved-$1,version=version+1,updated_at=$2
			WHERE plant_id=$3 AND part_code=$4`, part.Required, now, order.PlantID, part.Code); err != nil {
			return databaseError(ctx, "consume maintenance inventory", err)
		}
		if _, err = tx.ExecContext(ctx, `
			UPDATE maintenance_work_order_parts
			SET reserved_quantity=0,consumed_quantity=$1
			WHERE work_order_id=$2 AND part_code=$3`, part.Required, order.ID, part.Code); err != nil {
			return databaseError(ctx, "record consumed maintenance part", err)
		}
	}
	return nil
}

func releaseRequiredParts(ctx context.Context, tx *sql.Tx, order WorkOrder, now time.Time) error {
	parts, err := lockRequiredParts(ctx, tx, order)
	if err != nil {
		return err
	}
	for _, part := range parts {
		if part.Reserved == 0 {
			continue
		}
		if part.InventoryReserved < part.Reserved {
			return fmt.Errorf("%w: part %s reserved counter is inconsistent", ErrPartsUnavailable, part.Code)
		}
		if _, err = tx.ExecContext(ctx, `
			UPDATE maintenance_parts_inventory
			SET reserved=reserved-$1,version=version+1,updated_at=$2
			WHERE plant_id=$3 AND part_code=$4`, part.Reserved, now, order.PlantID, part.Code); err != nil {
			return databaseError(ctx, "release maintenance inventory", err)
		}
		if _, err = tx.ExecContext(ctx, `
			UPDATE maintenance_work_order_parts SET reserved_quantity=0
			WHERE work_order_id=$1 AND part_code=$2`, order.ID, part.Code); err != nil {
			return databaseError(ctx, "release work order part reservation", err)
		}
	}
	return nil
}

func cancelEscalation(ctx context.Context, tx *sql.Tx, workOrderID int64, now time.Time) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE maintenance_escalation_jobs
		SET status='cancelled',lease_owner=NULL,lease_token_digest=NULL,lease_until=NULL,
			completed_at=$1,updated_at=$1,version=version+1
		WHERE work_order_id=$2 AND status IN ('queued','retryable','leased')`, now, workOrderID)
	if err != nil {
		return databaseError(ctx, "cancel maintenance escalation", err)
	}
	return nil
}

func appendWorkOrderEvent(ctx context.Context, tx *sql.Tx, order WorkOrder, actor Actor, requestID, action string, from, to Status, at time.Time, details map[string]any) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("marshal maintenance event: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO maintenance_work_order_events(
			work_order_id,plant_id,from_status,to_status,owner_id,actor_id,request_id,action,details,occurred_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		order.ID, order.PlantID, from, to, order.OwnerID, actor.UserID, requestID, action, payload, at)
	if err != nil {
		return databaseError(ctx, "append maintenance event", err)
	}
	return nil
}

func appendWorkOrderAudit(ctx context.Context, tx *sql.Tx, requestID, action string, actor Actor, order WorkOrder, details map[string]any) error {
	return appendAudit(ctx, tx, requestID, "maintenance_work_order", strconv.FormatInt(order.ID, 10), action, actor, details)
}

func appendAudit(ctx context.Context, tx *sql.Tx, requestID, objectType, objectID, action string, actor Actor, details map[string]any) error {
	actorID := actor.UserID
	service := audit.Service{Repository: audit.Repository{DB: nil}}
	if err := service.SuccessTx(ctx, tx, requestID, objectType, objectID, action, &actorID, details); err != nil {
		return databaseError(ctx, "append maintenance audit", err)
	}
	return nil
}

func databaseNow(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return time.Time{}, databaseError(ctx, "read maintenance database clock", err)
	}
	return now.UTC(), nil
}

const workOrderColumns = `
	id,plant_id,asset_code,priority,status,owner_id,due_at,version,escalation_level,
	blocked_reason,created_at,updated_at,completed_at,cancelled_at`

type rowScanner interface {
	Scan(...any) error
}

func scanWorkOrder(scanner rowScanner) (WorkOrder, error) {
	var order WorkOrder
	var owner sql.NullInt64
	var due, completed, cancelled sql.NullTime
	var blocked sql.NullString
	err := scanner.Scan(
		&order.ID, &order.PlantID, &order.AssetCode, &order.Priority, &order.Status,
		&owner, &due, &order.Version, &order.EscalationLevel, &blocked,
		&order.CreatedAt, &order.UpdatedAt, &completed, &cancelled,
	)
	if err != nil {
		return WorkOrder{}, err
	}
	if owner.Valid {
		value := owner.Int64
		order.OwnerID = &value
	}
	if due.Valid {
		value := due.Time
		order.DueAt = &value
	}
	if blocked.Valid {
		value := blocked.String
		order.BlockedReason = &value
	}
	if completed.Valid {
		value := completed.Time
		order.CompletedAt = &value
	}
	if cancelled.Valid {
		value := cancelled.Time
		order.CancelledAt = &value
	}
	return order, nil
}

func versionError(order WorkOrder, expected int64) error {
	return fmt.Errorf("%w: work order %d expected %d, current %d", ErrWorkOrderVersion, order.ID, expected, order.Version)
}

func requireOneRow(result sql.Result, conflict error) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return conflict
	}
	return nil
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

func databaseError(ctx context.Context, operation string, err error) error {
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("%s: %w", operation, ctxErr)
	}
	return fmt.Errorf("%s: %w", operation, err)
}
