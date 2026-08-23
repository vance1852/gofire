package plant

import (
	"context"
	"github.com/vance1852/gofire/internal/ash"
	"github.com/vance1852/gofire/internal/burn"
	"github.com/vance1852/gofire/internal/dispatch"
	"github.com/vance1852/gofire/internal/emission"
	"github.com/vance1852/gofire/internal/intake"
	"testing"
	"time"
)

func policySet() Operations {
	return Operations{IntakePolicy: intake.IntakePolicy{RequirePermit: true, RequireWeighing: true, MaxConcurrent: 2}, BurnPolicy: burn.BurnPolicy{MinTemperature: 700, MaxTemperature: 1200, RequireChecklist: true, MaxBatchMinutes: 60}, EmissionPolicy: emission.EmissionPolicy{RequireCalibration: true, MaxGapMinutes: 5}, AshPolicy: ash.AshPolicy{RequireQuality: true, RequireCertificate: true, MaxMoisture: 20}, DispatchPolicy: dispatch.DispatchPolicy{RequirePermit: true, RequireSignature: true, MaxTransitHours: 2}}
}
func TestOperationsFlow(t *testing.T) {
	o := policySet()
	if o.Validate() != nil {
		t.Fatal(o.Validate())
	}
	d, err := o.Receive(context.Background(), intake.Delivery{Status: intake.Arrived}, true, true, true)
	if err != nil || d.Status != intake.Accepted {
		t.Fatal(err)
	}
	b, err := o.StartBurn(context.Background(), burn.Batch{Status: burn.Queued}, true, 900)
	if err != nil || b.Status != burn.Feeding {
		t.Fatal(err)
	}
	v, err := o.EvaluateEmission(context.Background(), "NOx", "mg/Nm3", 90, 100, true, false)
	if err != nil || v != emission.WithinLimit {
		t.Fatal(err)
	}
	lot, err := o.ReleaseAsh(context.Background(), ash.Lot{ID: 1, Status: ash.Stabilizing}, true, true, 10)
	if err != nil || lot.Status != ash.Released {
		t.Fatal(err)
	}
	m, err := o.Dispatch(context.Background(), dispatch.Manifest{ID: 1, Status: dispatch.Draft, Version: 1}, true, true)
	if err != nil || m.Status != dispatch.InTransit {
		t.Fatal(err)
	}
}
func TestOperationsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := policySet().Receive(ctx, intake.Delivery{Status: intake.Arrived}, true, true, true); err == nil {
		t.Fatal("expected cancellation")
	}
}
func TestOperationsSnapshot(t *testing.T) {
	o := policySet()
	now := time.Now()
	s := OperationSnapshot{Delivery: intake.Delivery{Status: intake.Accepted}, Batch: burn.Batch{Status: burn.Completed}, Emission: emission.WithinLimit, Lot: ash.Lot{Status: ash.Released}, Manifest: dispatch.Manifest{Status: dispatch.Delivered}, UpdatedAt: now}
	if err := o.Complete(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	s.Manifest.Status = dispatch.Draft
	if o.Complete(context.Background(), s) == nil {
		t.Fatal("incomplete snapshot accepted")
	}
}
