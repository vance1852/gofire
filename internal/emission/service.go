package emission

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

var (
	ErrInvalidUnit        = errors.New("invalid emission unit")
	ErrInvalidValue       = errors.New("invalid emission value")
	ErrInvalidRequest     = errors.New("invalid emission request")
	ErrLimitNotConfigured = errors.New("emission limit not configured")
	ErrBatchNotFound      = errors.New("emission batch not found")
	ErrBatchNotActive     = errors.New("emission batch is not active")
	ErrForbidden          = errors.New("emission operation forbidden")
	ErrRequestConflict    = errors.New("emission request conflict")
	ErrStoreUnavailable   = errors.New("emission store unavailable")
)

// SampleStore is the persistence boundary used by the monitoring workflow.
type SampleStore interface {
	RecordEvaluatedSample(context.Context, RecordCommand) (RecordResult, error)
}

type Actor struct {
	UserID  int64
	PlantID int64
	Role    string
}

type RecordCommand struct {
	Actor      Actor
	BatchID    int64
	RequestID  string
	RequestKey string
	Pollutant  string
	Unit       string
	Value      float64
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
	ID         int64
	LimitID    int64
	AlertID    int64
	Verdict    Verdict
	LimitValue float64
	SampledAt  time.Time
	Replayed   bool
}

// RecordSample resolves the active plant limit, evaluates the reading, and
// persists the evaluated sample for the owned batch.
func (s MonitorService) RecordSample(ctx context.Context, command RecordCommand) (RecordResult, error) {
	if err := ctx.Err(); err != nil {
		return RecordResult{}, err
	}
	command.RequestKey = strings.TrimSpace(command.RequestKey)
	command.RequestID = strings.TrimSpace(command.RequestID)
	command.Pollutant = strings.TrimSpace(command.Pollutant)
	command.Unit = strings.TrimSpace(command.Unit)
	if command.Actor.UserID < 1 || command.Actor.PlantID < 1 || command.BatchID < 1 ||
		command.RequestID == "" || len(command.RequestID) > 200 ||
		command.RequestKey == "" || len(command.RequestKey) > 200 {
		return RecordResult{}, ErrInvalidRequest
	}
	if command.Actor.Role != "compliance" && command.Actor.Role != "admin" {
		return RecordResult{}, ErrForbidden
	}
	if math.IsNaN(command.Value) || math.IsInf(command.Value, 0) || command.Value < 0 || command.Value >= 1_000_000_000 {
		return RecordResult{}, ErrInvalidValue
	}
	if err := ValidateUnit(command.Pollutant, command.Unit); err != nil {
		return RecordResult{}, err
	}
	if s.Store == nil {
		return RecordResult{}, ErrStoreUnavailable
	}
	return s.Store.RecordEvaluatedSample(ctx, command)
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
