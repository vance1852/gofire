package plant

import (
	"context"
	"fmt"
	"github.com/vance1852/gofire/internal/ash"
	"github.com/vance1852/gofire/internal/burn"
	"github.com/vance1852/gofire/internal/dispatch"
	"github.com/vance1852/gofire/internal/emission"
	"github.com/vance1852/gofire/internal/intake"
	"time"
)

type Operations struct {
	IntakePolicy   intake.IntakePolicy
	BurnPolicy     burn.BurnPolicy
	EmissionPolicy emission.EmissionPolicy
	AshPolicy      ash.AshPolicy
	DispatchPolicy dispatch.DispatchPolicy
}
type OperationSnapshot struct {
	Delivery  intake.Delivery
	Batch     burn.Batch
	Emission  emission.Verdict
	Lot       ash.Lot
	Manifest  dispatch.Manifest
	UpdatedAt time.Time
}

func (o Operations) Validate() error {
	policies := []error{o.IntakePolicy.Validate(), o.BurnPolicy.Validate(), o.EmissionPolicy.Validate(), o.AshPolicy.Validate(), o.DispatchPolicy.Validate()}
	for _, err := range policies {
		if err != nil {
			return err
		}
	}
	return nil
}
func (o Operations) Receive(ctx context.Context, delivery intake.Delivery, permit, weighed, known bool) (intake.Delivery, error) {
	if err := ctx.Err(); err != nil {
		return delivery, err
	}
	if !o.IntakePolicy.Allows(permit, weighed, known) {
		return delivery, fmt.Errorf("delivery does not satisfy intake policy")
	}
	if delivery.Status != intake.Arrived {
		return delivery, fmt.Errorf("delivery must be arrived")
	}
	return delivery.Transition(intake.Accepted)
}
func (o Operations) StartBurn(ctx context.Context, batch burn.Batch, checklistComplete bool, temperature float64) (burn.Batch, error) {
	if err := ctx.Err(); err != nil {
		return batch, err
	}
	if o.BurnPolicy.RequireChecklist && !checklistComplete {
		return batch, fmt.Errorf("burn checklist incomplete")
	}
	if !o.BurnPolicy.Within(temperature) {
		return batch, fmt.Errorf("temperature outside policy")
	}
	return burn.Advance(batch, burn.Feeding, time.Now())
}
func (o Operations) EvaluateEmission(ctx context.Context, pollutant, unit string, value, limit float64, calibrated, estimated bool) (emission.Verdict, error) {
	if err := ctx.Err(); err != nil {
		return emission.Pending, err
	}
	if !o.EmissionPolicy.Accepts(calibrated, estimated) {
		return emission.Pending, fmt.Errorf("emission sample rejected by policy")
	}
	return emission.Evaluate(emission.Sample{Pollutant: pollutant, Unit: unit, Value: value, Limit: limit})
}
func (o Operations) ReleaseAsh(ctx context.Context, lot ash.Lot, quality, certificate bool, moisture float64) (ash.Lot, error) {
	if err := ctx.Err(); err != nil {
		return lot, err
	}
	if !o.AshPolicy.Allows(quality, certificate, moisture) {
		return lot, fmt.Errorf("ash release rejected by policy")
	}
	return ash.Release(lot, true)
}
func (o Operations) Dispatch(ctx context.Context, manifest dispatch.Manifest, permit, signed bool) (dispatch.Manifest, error) {
	if err := ctx.Err(); err != nil {
		return manifest, err
	}
	if !o.DispatchPolicy.Allows(permit, signed) {
		return manifest, fmt.Errorf("dispatch rejected by policy")
	}
	sealed, err := dispatch.Seal(manifest)
	if err != nil {
		return manifest, err
	}
	return dispatch.Dispatch(sealed)
}
func (o Operations) Complete(ctx context.Context, s OperationSnapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.Delivery.Status != intake.Accepted || s.Batch.Status != burn.Completed || s.Emission == emission.Exceeded || s.Lot.Status != ash.Released || s.Manifest.Status != dispatch.Delivered {
		return fmt.Errorf("operation invariants incomplete")
	}
	return nil
}

func (o Operations) Ready() bool {
	return o.Validate() == nil
}

func (o Operations) StageSummary(s OperationSnapshot) string {
	return fmt.Sprintf("delivery=%s batch=%s emission=%s ash=%s manifest=%s", s.Delivery.Status, s.Batch.Status, s.Emission, s.Lot.Status, s.Manifest.Status)
}
