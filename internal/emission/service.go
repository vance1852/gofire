package emission

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	ErrInvalidUnit        = errors.New("invalid emission unit")
	ErrLimitNotConfigured = errors.New("emission limit not configured")
	ErrBatchNotFound      = errors.New("emission batch not found")
	ErrStoreUnavailable   = errors.New("emission store unavailable")
)

// SampleStore is the persistence boundary used by the monitoring workflow.
type SampleStore interface {
	ActiveLimit(ctx context.Context, plantID int64, pollutant string, at time.Time) (Limit, error)
	BatchBelongsToPlant(ctx context.Context, plantID, batchID int64) (bool, error)
	Record(ctx context.Context, batchID int64, s Sample, at time.Time) (int64, error)
}

type MonitorService struct {
	Limits map[string]float64
	Store  SampleStore
	Clock  func() time.Time
}

func (s MonitorService) Record(ctx context.Context, pollutant, unit string, value float64) (Verdict, error) {
	if err := ctx.Err(); err != nil {
		return Pending, err
	}
	if err := ValidateUnit(pollutant, unit); err != nil {
		return Pending, err
	}
	limit, ok := s.Limits[pollutant]
	if !ok {
		return Pending, fmt.Errorf("%w: %s", ErrLimitNotConfigured, pollutant)
	}
	return Evaluate(Sample{Pollutant: pollutant, Unit: unit, Value: value, Limit: limit})
}

type RecordResult struct {
	ID        int64
	Verdict   Verdict
	SampledAt time.Time
}

// RecordSample resolves the active plant limit, evaluates the reading, and
// persists the evaluated sample for the owned batch.
func (s MonitorService) RecordSample(ctx context.Context, plantID, batchID int64, pollutant, unit string, value float64) (RecordResult, error) {
	if err := ctx.Err(); err != nil {
		return RecordResult{}, err
	}
	if err := ValidateUnit(pollutant, unit); err != nil {
		return RecordResult{}, err
	}
	if s.Store == nil {
		return RecordResult{}, ErrStoreUnavailable
	}
	at := s.At()
	belongs, err := s.Store.BatchBelongsToPlant(ctx, plantID, batchID)
	if err != nil {
		return RecordResult{}, fmt.Errorf("check emission batch ownership: %w", err)
	}
	if !belongs {
		return RecordResult{}, ErrBatchNotFound
	}
	limit, err := s.Store.ActiveLimit(ctx, plantID, pollutant, at)
	if err != nil {
		return RecordResult{}, err
	}
	if limit.Unit != unit {
		return RecordResult{}, fmt.Errorf("%w: expected %s for %s", ErrInvalidUnit, limit.Unit, pollutant)
	}
	checker := MonitorService{Limits: map[string]float64{pollutant: limit.Value}}
	verdict, err := checker.Record(ctx, pollutant, unit, value)
	if err != nil {
		return RecordResult{}, err
	}
	id, err := s.Store.Record(ctx, batchID, Sample{Pollutant: pollutant, Unit: unit, Value: value, Limit: limit.Value}, at)
	if err != nil {
		return RecordResult{}, fmt.Errorf("record emission sample: %w", err)
	}
	return RecordResult{ID: id, Verdict: verdict, SampledAt: at}, nil
}
func (s MonitorService) Scan(ctx context.Context, readings []Reading) []Incident {
	if ctx.Err() != nil {
		return nil
	}
	limits := s.Limits
	return GroupIncidents(append([]Reading(nil), readings...), limits)
}
func (s MonitorService) At() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}
