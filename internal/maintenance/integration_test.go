package maintenance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/vance1852/gofire/internal/platform"
)

func maintenanceIntegrationDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("GOFIRE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("GOFIRE_TEST_DATABASE_URL is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(12)
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err = platform.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}

type maintenanceFixture struct {
	db          *sql.DB
	service     *Service
	plantID     int64
	admin       Actor
	technician  Actor
	assetCode   string
	requestBase string
}

func newMaintenanceFixture(t *testing.T) maintenanceFixture {
	t.Helper()
	db := maintenanceIntegrationDB(t)
	service, err := NewService(Repository{DB: db})
	if err != nil {
		t.Fatal(err)
	}
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var plantID, adminID, technicianID int64
	if err = db.QueryRowContext(ctx, `
		INSERT INTO plants(code,name) VALUES($1,$2) RETURNING id`,
		"maintenance-"+suffix, "Maintenance Test Plant").Scan(&plantID); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, `
		INSERT INTO users(plant_id,username,role,password_hash)
		VALUES($1,$2,'admin','test-hash') RETURNING id`,
		plantID, "maintenance-admin-"+suffix).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, `
		INSERT INTO users(plant_id,username,role,password_hash)
		VALUES($1,$2,'maintenance','test-hash') RETURNING id`,
		plantID, "maintenance-tech-"+suffix).Scan(&technicianID); err != nil {
		t.Fatal(err)
	}
	fixture := maintenanceFixture{
		db:          db,
		service:     service,
		plantID:     plantID,
		admin:       Actor{UserID: adminID, PlantID: plantID, Role: RoleAdmin},
		technician:  Actor{UserID: technicianID, PlantID: plantID, Role: RoleMaintenance},
		assetCode:   "FURNACE-" + suffix[:8],
		requestBase: suffix,
	}
	if _, err = service.RegisterAsset(ctx, fixture.admin, fixture.assetCode, "primary combustion chamber", fixture.request("asset")); err != nil {
		t.Fatal(err)
	}
	if err = service.ConfigureTechnician(ctx, fixture.admin, technicianID, true, 3, fixture.request("technician")); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func (f maintenanceFixture) request(action string) string {
	return "maintenance-" + f.requestBase + "-" + action
}

func (f maintenanceFixture) createOrder(t *testing.T, name string, dueAt *time.Time, parts []PartRequirement) WorkOrder {
	t.Helper()
	order, err := f.service.Create(context.Background(), f.admin, CreateWorkOrderInput{
		AssetCode: f.assetCode,
		Priority:  PriorityHigh,
		DueAt:     dueAt,
		RequestID: f.request("create-" + name),
		Checks: []CheckRequirement{
			{Key: "interlock", Required: true},
			{Key: "seal", Required: true},
		},
		Parts: parts,
	})
	if err != nil {
		t.Fatal(err)
	}
	return order
}

func TestPostgresMaintenanceLifecycleKeepsStatePartsEventsAndAuditAtomic(t *testing.T) {
	f := newMaintenanceFixture(t)
	ctx := context.Background()
	if err := f.service.SetPartStock(ctx, f.admin, "SEAL-KIT", 4, 0, f.request("stock")); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(4 * time.Hour)
	order := f.createOrder(t, "lifecycle", &due, []PartRequirement{{Code: "SEAL-KIT", Quantity: 2}})

	order, err := f.service.Assign(ctx, f.admin, AssignWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version,
		TechnicianID: f.technician.UserID, RequestID: f.request("assign"),
	})
	if err != nil {
		t.Fatal(err)
	}
	order, err = f.service.Start(ctx, f.technician, MoveWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, RequestID: f.request("start"),
	})
	if err != nil {
		t.Fatal(err)
	}
	var onHand, reserved int64
	if err = f.db.QueryRow(`SELECT on_hand,reserved FROM maintenance_parts_inventory WHERE plant_id=$1 AND part_code='SEAL-KIT'`, f.plantID).Scan(&onHand, &reserved); err != nil {
		t.Fatal(err)
	}
	if onHand != 4 || reserved != 2 {
		t.Fatalf("inventory after start on_hand=%d reserved=%d", onHand, reserved)
	}
	order, err = f.service.RecordCheck(ctx, f.technician, RecordCheckInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, CheckKey: "interlock",
		Passed: true, RequestID: f.request("check-interlock"),
	})
	if err != nil {
		t.Fatal(err)
	}
	order, err = f.service.RecordCheck(ctx, f.technician, RecordCheckInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, CheckKey: "seal",
		Passed: true, RequestID: f.request("check-seal"),
	})
	if err != nil {
		t.Fatal(err)
	}
	order, err = f.service.Complete(ctx, f.technician, MoveWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, RequestID: f.request("complete"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if order.Status != Completed || order.CompletedAt == nil || order.Version != 6 {
		t.Fatalf("completed order=%#v", order)
	}
	if err = f.db.QueryRow(`SELECT on_hand,reserved FROM maintenance_parts_inventory WHERE plant_id=$1 AND part_code='SEAL-KIT'`, f.plantID).Scan(&onHand, &reserved); err != nil {
		t.Fatal(err)
	}
	if onHand != 2 || reserved != 0 {
		t.Fatalf("inventory after completion on_hand=%d reserved=%d", onHand, reserved)
	}
	events, err := f.service.Events(ctx, f.admin, order.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantActions := []string{"create", "assign", "start", "check_passed", "check_passed", "complete"}
	if len(events) != len(wantActions) {
		t.Fatalf("events=%#v", events)
	}
	for index, action := range wantActions {
		if events[index].Action != action || events[index].PlantID != f.plantID {
			t.Fatalf("event[%d]=%#v want action %s", index, events[index], action)
		}
	}
	var auditCount int
	if err = f.db.QueryRow(`
		SELECT count(*) FROM audit_events
		WHERE object_type='maintenance_work_order' AND object_id=$1`,
		strconv.FormatInt(order.ID, 10)).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 6 {
		t.Fatalf("work order audits=%d want 6", auditCount)
	}
}

func TestPostgresMaintenanceFailedCheckBlocksUntilItPasses(t *testing.T) {
	f := newMaintenanceFixture(t)
	order := f.createOrder(t, "blocked", nil, nil)
	var err error
	order, err = f.service.Assign(context.Background(), f.admin, AssignWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, TechnicianID: f.technician.UserID, RequestID: f.request("blocked-assign"),
	})
	if err != nil {
		t.Fatal(err)
	}
	order, err = f.service.Start(context.Background(), f.technician, MoveWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, RequestID: f.request("blocked-start"),
	})
	if err != nil {
		t.Fatal(err)
	}
	order, err = f.service.RecordCheck(context.Background(), f.technician, RecordCheckInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, CheckKey: "seal", Passed: false,
		Finding: "seal pressure below threshold", RequestID: f.request("blocked-fail"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if order.Status != Blocked || order.BlockedReason == nil {
		t.Fatalf("failed check did not block order: %#v", order)
	}
	if _, err = f.service.Resume(context.Background(), f.technician, MoveWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, RequestID: f.request("blocked-early-resume"),
	}); !errors.Is(err, ErrChecksIncomplete) {
		t.Fatalf("early resume error=%v", err)
	}
	order, err = f.service.RecordCheck(context.Background(), f.technician, RecordCheckInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, CheckKey: "seal", Passed: true,
		RequestID: f.request("blocked-pass"),
	})
	if err != nil {
		t.Fatal(err)
	}
	order, err = f.service.Resume(context.Background(), f.technician, MoveWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, RequestID: f.request("blocked-resume"),
	})
	if err != nil || order.Status != InProgress || order.BlockedReason != nil {
		t.Fatalf("resumed order=%#v err=%v", order, err)
	}
}

func TestPostgresMaintenanceConcurrentAssignmentEnforcesTechnicianCapacity(t *testing.T) {
	f := newMaintenanceFixture(t)
	ctx := context.Background()
	if err := f.service.ConfigureTechnician(ctx, f.admin, f.technician.UserID, true, 1, f.request("capacity-one")); err != nil {
		t.Fatal(err)
	}
	var secondAdminID int64
	if err := f.db.QueryRow(`
		INSERT INTO users(plant_id,username,role,password_hash)
		VALUES($1,$2,'admin','test-hash') RETURNING id`,
		f.plantID, "maintenance-second-admin-"+f.requestBase).Scan(&secondAdminID); err != nil {
		t.Fatal(err)
	}
	secondAdmin := Actor{UserID: secondAdminID, PlantID: f.plantID, Role: RoleAdmin}
	orders := []WorkOrder{f.createOrder(t, "capacity-a", nil, nil), f.createOrder(t, "capacity-b", nil, nil)}
	actors := []Actor{f.admin, secondAdmin}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var workers sync.WaitGroup
	for index := range orders {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			<-start
			_, assignErr := f.service.Assign(ctx, actors[index], AssignWorkOrderInput{
				WorkOrderID: orders[index].ID, ExpectedVersion: orders[index].Version,
				TechnicianID: f.technician.UserID, RequestID: f.request(fmt.Sprintf("capacity-assign-%d", index)),
			})
			errs <- assignErr
		}(index)
	}
	close(start)
	workers.Wait()
	close(errs)
	succeeded, unavailable := 0, 0
	for err := range errs {
		if err == nil {
			succeeded++
		} else if errors.Is(err, ErrTechnicianUnavailable) {
			unavailable++
		} else {
			t.Fatalf("unexpected assignment error: %v", err)
		}
	}
	if succeeded != 1 || unavailable != 1 {
		t.Fatalf("assignments succeeded=%d unavailable=%d", succeeded, unavailable)
	}
}

func TestPostgresMaintenanceConcurrentAssignmentHonorsExpectedVersion(t *testing.T) {
	f := newMaintenanceFixture(t)
	order := f.createOrder(t, "version-race", nil, nil)
	var secondAdminID int64
	if err := f.db.QueryRow(`
		INSERT INTO users(plant_id,username,role,password_hash)
		VALUES($1,$2,'admin','test-hash') RETURNING id`,
		f.plantID, "maintenance-version-admin-"+f.requestBase).Scan(&secondAdminID); err != nil {
		t.Fatal(err)
	}
	actors := []Actor{
		f.admin,
		{UserID: secondAdminID, PlantID: f.plantID, Role: RoleAdmin},
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var workers sync.WaitGroup
	for index := range actors {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			<-start
			_, assignErr := f.service.Assign(context.Background(), actors[index], AssignWorkOrderInput{
				WorkOrderID: order.ID, ExpectedVersion: order.Version,
				TechnicianID: f.technician.UserID, RequestID: f.request(fmt.Sprintf("version-assign-%d", index)),
			})
			errs <- assignErr
		}(index)
	}
	close(start)
	workers.Wait()
	close(errs)
	succeeded, conflicts := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrWorkOrderVersion):
			conflicts++
		default:
			t.Fatalf("unexpected concurrent assignment error: %v", err)
		}
	}
	if succeeded != 1 || conflicts != 1 {
		t.Fatalf("assignments succeeded=%d version_conflicts=%d", succeeded, conflicts)
	}
	var assignmentEvents int
	if err := f.db.QueryRow(`SELECT count(*) FROM maintenance_work_order_events WHERE work_order_id=$1 AND action='assign'`, order.ID).Scan(&assignmentEvents); err != nil {
		t.Fatal(err)
	}
	if assignmentEvents != 1 {
		t.Fatalf("assignment events=%d want 1", assignmentEvents)
	}
}

func TestPostgresMaintenanceRejectsCrossPlantActorAndOwner(t *testing.T) {
	f := newMaintenanceFixture(t)
	other := newMaintenanceFixture(t)
	order := f.createOrder(t, "tenant", nil, nil)
	if _, err := f.service.WorkOrder(context.Background(), other.admin, order.ID); !errors.Is(err, ErrWorkOrderNotFound) {
		t.Fatalf("cross-plant read error=%v", err)
	}
	if _, err := f.service.Assign(context.Background(), f.admin, AssignWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version,
		TechnicianID: other.technician.UserID, RequestID: f.request("cross-plant-assign"),
	}); !errors.Is(err, ErrTechnicianUnavailable) {
		t.Fatalf("cross-plant assignment error=%v", err)
	}
	if _, err := f.db.Exec(`UPDATE maintenance_work_orders SET owner_id=$1 WHERE id=$2`, other.technician.UserID, order.ID); err == nil {
		t.Fatal("database accepted a cross-plant work order owner")
	}
}

func TestPostgresMaintenanceContextCancellationRollsBackWaitingAssignment(t *testing.T) {
	f := newMaintenanceFixture(t)
	order := f.createOrder(t, "cancel-wait", nil, nil)
	lockTx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer lockTx.Rollback()
	if _, err = lockTx.Exec(`SELECT user_id FROM maintenance_technicians WHERE user_id=$1 FOR UPDATE`, f.technician.UserID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, err = f.service.Assign(ctx, f.admin, AssignWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version,
		TechnicianID: f.technician.UserID, RequestID: f.request("cancelled-assignment"),
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("assignment error=%v", err)
	}
	var status Status
	if err = f.db.QueryRow(`SELECT status FROM maintenance_work_orders WHERE id=$1`, order.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != Open {
		t.Fatalf("status after cancelled assignment=%s", status)
	}
}

func TestPostgresMaintenanceAuditFailureRollsBackStateInventoryAndEvent(t *testing.T) {
	f := newMaintenanceFixture(t)
	if err := f.service.SetPartStock(context.Background(), f.admin, "ROLLBACK-PART", 2, 0, f.request("rollback-stock")); err != nil {
		t.Fatal(err)
	}
	order := f.createOrder(t, "rollback", nil, []PartRequirement{{Code: "ROLLBACK-PART", Quantity: 2}})
	var err error
	order, err = f.service.Assign(context.Background(), f.admin, AssignWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version,
		TechnicianID: f.technician.UserID, RequestID: f.request("rollback-assign"),
	})
	if err != nil {
		t.Fatal(err)
	}
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	functionName := pq.QuoteIdentifier("fail_maintenance_audit_" + suffix)
	triggerName := pq.QuoteIdentifier("fail_maintenance_audit_trigger_" + suffix)
	if _, err = f.db.Exec(`CREATE FUNCTION ` + functionName + `() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced maintenance audit outage'; END; $$`); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`CREATE TRIGGER ` + triggerName + ` BEFORE INSERT ON audit_events FOR EACH ROW
		WHEN (NEW.object_type='maintenance_work_order' AND NEW.object_id='` + strconv.FormatInt(order.ID, 10) + `' AND NEW.action='maintenance.work_order.start')
		EXECUTE FUNCTION ` + functionName + `()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.db.Exec(`DROP TRIGGER IF EXISTS ` + triggerName + ` ON audit_events`)
		_, _ = f.db.Exec(`DROP FUNCTION IF EXISTS ` + functionName + `()`)
	})
	_, err = f.service.Start(context.Background(), f.technician, MoveWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, RequestID: f.request("rollback-start"),
	})
	if err == nil || !strings.Contains(err.Error(), "forced maintenance audit outage") {
		t.Fatalf("start error=%v", err)
	}
	var status Status
	var version, reserved, startEvents int64
	if err = f.db.QueryRow(`SELECT status,version FROM maintenance_work_orders WHERE id=$1`, order.ID).Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if err = f.db.QueryRow(`SELECT reserved FROM maintenance_parts_inventory WHERE plant_id=$1 AND part_code='ROLLBACK-PART'`, f.plantID).Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	if err = f.db.QueryRow(`SELECT count(*) FROM maintenance_work_order_events WHERE work_order_id=$1 AND action='start'`, order.ID).Scan(&startEvents); err != nil {
		t.Fatal(err)
	}
	if status != Assigned || version != order.Version || reserved != 0 || startEvents != 0 {
		t.Fatalf("rollback status=%s version=%d reserved=%d start_events=%d", status, version, reserved, startEvents)
	}
}

func TestPostgresMaintenanceEscalationLeaseRetriesExpiresAndPersistsOnlyDigest(t *testing.T) {
	f := newMaintenanceFixture(t)
	due := time.Now().Add(time.Hour)
	order := f.createOrder(t, "escalation", &due, nil)
	if _, err := f.db.Exec(`UPDATE maintenance_work_orders SET due_at=clock_timestamp()-interval '1 minute' WHERE id=$1`, order.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE maintenance_escalation_jobs SET available_at=clock_timestamp()-interval '1 minute' WHERE work_order_id=$1`, order.ID); err != nil {
		t.Fatal(err)
	}
	worker, err := NewEscalationWorker(Repository{DB: f.db}, f.plantID, "maintenance-worker-a", time.Minute, 3)
	if err != nil {
		t.Fatal(err)
	}
	lease, found, err := worker.Claim(context.Background())
	if err != nil || !found {
		t.Fatalf("claim found=%v err=%v", found, err)
	}
	var storedDigest []byte
	if err = f.db.QueryRow(`SELECT lease_token_digest FROM maintenance_escalation_jobs WHERE id=$1`, lease.Job.ID).Scan(&storedDigest); err != nil {
		t.Fatal(err)
	}
	if len(storedDigest) != 32 || string(storedDigest) == lease.Token {
		t.Fatalf("stored lease credential is not a SHA-256 digest: len=%d", len(storedDigest))
	}
	lease, err = worker.Renew(context.Background(), lease)
	if err != nil {
		t.Fatal(err)
	}
	failed, err := worker.Fail(context.Background(), lease, errors.New("temporary notification outage"), time.Minute)
	if err != nil || failed.Status != EscalationRetryable || failed.LeaseOwner != nil || failed.LeaseUntil != nil {
		t.Fatalf("failed job=%#v err=%v", failed, err)
	}
	if _, err = f.db.Exec(`UPDATE maintenance_escalation_jobs SET available_at=clock_timestamp()-interval '1 second' WHERE id=$1`, failed.ID); err != nil {
		t.Fatal(err)
	}
	lease, found, err = worker.Claim(context.Background())
	if err != nil || !found {
		t.Fatalf("reclaim found=%v err=%v", found, err)
	}
	if _, err = f.db.Exec(`UPDATE maintenance_escalation_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, lease.Job.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err = worker.Escalate(context.Background(), lease); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("expired escalation error=%v", err)
	}
	lease, found, err = worker.Claim(context.Background())
	if err != nil || !found {
		t.Fatalf("post-expiry claim found=%v err=%v", found, err)
	}
	escalated, completedJob, err := worker.Escalate(context.Background(), lease)
	if err != nil {
		t.Fatal(err)
	}
	if escalated.EscalationLevel != 1 || completedJob.Status != EscalationSucceeded || completedJob.CompletedAt == nil || completedJob.LeaseOwner != nil {
		t.Fatalf("escalated=%#v job=%#v", escalated, completedJob)
	}
	var workerEvent, workerAudit int
	if err = f.db.QueryRow(`SELECT count(*) FROM maintenance_work_order_events WHERE work_order_id=$1 AND action='escalate'`, order.ID).Scan(&workerEvent); err != nil {
		t.Fatal(err)
	}
	if err = f.db.QueryRow(`SELECT count(*) FROM audit_events WHERE object_type='maintenance_escalation_job' AND object_id=$1`, strconv.FormatInt(completedJob.ID, 10)).Scan(&workerAudit); err != nil {
		t.Fatal(err)
	}
	if workerEvent != 1 || workerAudit < 4 {
		t.Fatalf("worker events=%d audits=%d", workerEvent, workerAudit)
	}
}

func TestPostgresMaintenanceConcurrentEscalationClaimHasOneOwner(t *testing.T) {
	f := newMaintenanceFixture(t)
	due := time.Now().Add(time.Hour)
	order := f.createOrder(t, "claim-race", &due, nil)
	if _, err := f.db.Exec(`UPDATE maintenance_work_orders SET due_at=clock_timestamp()-interval '1 minute' WHERE id=$1`, order.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE maintenance_escalation_jobs SET available_at=clock_timestamp()-interval '1 minute' WHERE work_order_id=$1`, order.ID); err != nil {
		t.Fatal(err)
	}
	workers := make([]*EscalationWorker, 2)
	var err error
	for index := range workers {
		workers[index], err = NewEscalationWorker(Repository{DB: f.db}, f.plantID, fmt.Sprintf("maintenance-claim-worker-%d", index), time.Minute, 3)
		if err != nil {
			t.Fatal(err)
		}
	}
	type claimResult struct {
		lease EscalationLease
		found bool
		err   error
	}
	start := make(chan struct{})
	results := make(chan claimResult, 2)
	var claims sync.WaitGroup
	for _, worker := range workers {
		claims.Add(1)
		go func(worker *EscalationWorker) {
			defer claims.Done()
			<-start
			lease, found, claimErr := worker.Claim(context.Background())
			results <- claimResult{lease: lease, found: found, err: claimErr}
		}(worker)
	}
	close(start)
	claims.Wait()
	close(results)
	found := 0
	var owner string
	for result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.found {
			found++
			if result.lease.Job.LeaseOwner != nil {
				owner = *result.lease.Job.LeaseOwner
			}
		}
	}
	if found != 1 || owner == "" {
		t.Fatalf("claims found=%d owner=%q", found, owner)
	}
}

func TestPostgresMaintenanceExpiredFinalLeaseBecomesPermanentFailure(t *testing.T) {
	f := newMaintenanceFixture(t)
	due := time.Now().Add(time.Hour)
	order := f.createOrder(t, "exhausted-lease", &due, nil)
	if _, err := f.db.Exec(`UPDATE maintenance_work_orders SET due_at=clock_timestamp()-interval '1 minute' WHERE id=$1`, order.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE maintenance_escalation_jobs SET available_at=clock_timestamp()-interval '1 minute' WHERE work_order_id=$1`, order.ID); err != nil {
		t.Fatal(err)
	}
	worker, err := NewEscalationWorker(Repository{DB: f.db}, f.plantID, "maintenance-final-attempt-worker", time.Minute, 1)
	if err != nil {
		t.Fatal(err)
	}
	lease, found, err := worker.Claim(context.Background())
	if err != nil || !found {
		t.Fatalf("initial claim found=%v err=%v", found, err)
	}
	if _, err = f.db.Exec(`UPDATE maintenance_escalation_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, lease.Job.ID); err != nil {
		t.Fatal(err)
	}
	if _, found, err = worker.Claim(context.Background()); err != nil || found {
		t.Fatalf("claim after final worker loss found=%v err=%v", found, err)
	}
	var status EscalationStatus
	var digest []byte
	var completedAt sql.NullTime
	if err = f.db.QueryRow(`SELECT status,lease_token_digest,completed_at FROM maintenance_escalation_jobs WHERE id=$1`, lease.Job.ID).Scan(&status, &digest, &completedAt); err != nil {
		t.Fatal(err)
	}
	if status != EscalationFailed || digest != nil || !completedAt.Valid {
		t.Fatalf("exhausted job status=%s digest=%x completed_at=%v", status, digest, completedAt)
	}
}

func TestPostgresMaintenanceCancellationReleasesPartsAndFencesWorker(t *testing.T) {
	f := newMaintenanceFixture(t)
	if err := f.service.SetPartStock(context.Background(), f.admin, "CANCEL-PART", 1, 0, f.request("cancel-stock")); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(time.Hour)
	order := f.createOrder(t, "cancel", &due, []PartRequirement{{Code: "CANCEL-PART", Quantity: 1}})
	var err error
	order, err = f.service.Assign(context.Background(), f.admin, AssignWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version,
		TechnicianID: f.technician.UserID, RequestID: f.request("cancel-assign"),
	})
	if err != nil {
		t.Fatal(err)
	}
	order, err = f.service.Start(context.Background(), f.technician, MoveWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version, RequestID: f.request("cancel-start"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE maintenance_work_orders SET due_at=clock_timestamp()-interval '1 minute' WHERE id=$1`, order.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE maintenance_escalation_jobs SET available_at=clock_timestamp()-interval '1 minute' WHERE work_order_id=$1`, order.ID); err != nil {
		t.Fatal(err)
	}
	worker, err := NewEscalationWorker(Repository{DB: f.db}, f.plantID, "maintenance-worker-cancel", time.Minute, 3)
	if err != nil {
		t.Fatal(err)
	}
	lease, found, err := worker.Claim(context.Background())
	if err != nil || !found {
		t.Fatalf("claim found=%v err=%v", found, err)
	}
	order, err = f.service.Cancel(context.Background(), f.technician, MoveWorkOrderInput{
		WorkOrderID: order.ID, ExpectedVersion: order.Version,
		Reason: "asset removed from service", RequestID: f.request("cancel-order"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = worker.Escalate(context.Background(), lease); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("cancelled lease error=%v", err)
	}
	var reserved int64
	var jobStatus EscalationStatus
	var digest []byte
	if err = f.db.QueryRow(`SELECT reserved FROM maintenance_parts_inventory WHERE plant_id=$1 AND part_code='CANCEL-PART'`, f.plantID).Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	if err = f.db.QueryRow(`SELECT status,lease_token_digest FROM maintenance_escalation_jobs WHERE id=$1`, lease.Job.ID).Scan(&jobStatus, &digest); err != nil {
		t.Fatal(err)
	}
	if order.Status != Cancelled || reserved != 0 || jobStatus != EscalationCancelled || digest != nil {
		t.Fatalf("order=%s reserved=%d job=%s digest=%x", order.Status, reserved, jobStatus, digest)
	}
}

func TestPostgresMaintenanceMigrationRejectsHistoricalCrossPlantOwner(t *testing.T) {
	admin := maintenanceIntegrationDB(t)
	schema := "gofire_maintenance_upgrade_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = admin.ExecContext(cleanupCtx, `DROP SCHEMA IF EXISTS `+pq.QuoteIdentifier(schema)+` CASCADE`)
	})
	dsn, err := maintenanceSchemaDSN(os.Getenv("GOFIRE_TEST_DATABASE_URL"), schema)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err = db.ExecContext(ctx, `CREATE TABLE schema_migrations(version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join("..", "platform", "migrations")
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".sql") && entry.Name() < "010" {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		content, readErr := os.ReadFile(filepath.Join(directory, name))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = db.ExecContext(ctx, string(content)); err != nil {
			t.Fatalf("install legacy migration %s: %v", name, err)
		}
		if _, err = db.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES($1)`, name); err != nil {
			t.Fatal(err)
		}
	}
	var firstPlant, secondPlant, ownerID int64
	if err = db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES('MAINT-UP-A','A') RETURNING id`).Scan(&firstPlant); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, `INSERT INTO plants(code,name) VALUES('MAINT-UP-B','B') RETURNING id`).Scan(&secondPlant); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, `
		INSERT INTO users(plant_id,username,role,password_hash)
		VALUES($1,'legacy-cross-owner','maintenance','hash') RETURNING id`, secondPlant).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `
		INSERT INTO maintenance_work_orders(plant_id,asset_code,priority,status,owner_id)
		VALUES($1,'FURNACE-LEGACY','high','assigned',$2)`, firstPlant, ownerID); err != nil {
		t.Fatal(err)
	}
	err = platform.ApplyMigrations(ctx, db)
	if err == nil || !strings.Contains(err.Error(), "maintenance upgrade conflict: work order") {
		t.Fatalf("migration error=%v", err)
	}
	var applied bool
	if queryErr := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='010_maintenance_integrity.sql')`).Scan(&applied); queryErr != nil {
		t.Fatal(queryErr)
	}
	if applied {
		t.Fatal("failed maintenance migration was recorded as applied")
	}
}

func maintenanceSchemaDSN(dsn, schema string) (string, error) {
	if !strings.Contains(dsn, "://") {
		return strings.TrimSpace(dsn) + " search_path=" + schema, nil
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
