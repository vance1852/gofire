package emission

import (
	"context"
	"errors"
	"math"
	"testing"
)

type recordingSampleStore struct {
	command RecordCommand
	result  RecordResult
	called  int
}

func (s *recordingSampleStore) RecordEvaluatedSample(_ context.Context, command RecordCommand) (RecordResult, error) {
	s.command = command
	s.called++
	return s.result, nil
}

func TestMonitorService(t *testing.T) {
	s := MonitorService{Limits: map[string]float64{"NOx": 100}}
	if v, err := s.Record(context.Background(), "NOx", "mg/Nm3", 101); err != nil || v != Exceeded {
		t.Fatalf("%v %v", v, err)
	}
	if _, err := s.Record(context.Background(), "SO2", "mg/Nm3", 1); !errors.Is(err, ErrLimitNotConfigured) {
		t.Fatal("missing limit accepted")
	}
	if _, err := s.Record(context.Background(), "NOx", "ppm", 1); !errors.Is(err, ErrInvalidUnit) {
		t.Fatalf("invalid unit error = %v", err)
	}
}

func TestMonitorServiceValidatesTrustedRecordCommand(t *testing.T) {
	store := &recordingSampleStore{result: RecordResult{ID: 42, Verdict: WithinLimit}}
	service := MonitorService{Store: store}
	valid := RecordCommand{
		Actor:      Actor{UserID: 7, PlantID: 3, Role: "compliance"},
		BatchID:    9,
		RequestID:  "request-9",
		RequestKey: "sample-9",
		Pollutant:  "NOx",
		Unit:       "mg/Nm3",
		Value:      85,
	}
	result, err := service.RecordSample(context.Background(), valid)
	if err != nil || result.ID != 42 || store.called != 1 || store.command != valid {
		t.Fatalf("result=%#v err=%v called=%d command=%#v", result, err, store.called, store.command)
	}

	invalid := []RecordCommand{
		{},
		{Actor: Actor{UserID: 7, PlantID: 3, Role: "operator"}, BatchID: 9, RequestID: "r", RequestKey: "k", Pollutant: "NOx", Unit: "mg/Nm3", Value: 85},
		{Actor: Actor{UserID: 7, PlantID: 3, Role: "compliance"}, BatchID: 9, RequestID: "r", RequestKey: "k", Pollutant: "NOx", Unit: "mg/Nm3", Value: math.NaN()},
		{Actor: Actor{UserID: 7, PlantID: 3, Role: "compliance"}, BatchID: 9, RequestID: "r", RequestKey: "k", Pollutant: "NOx", Unit: "mg/Nm3", Value: -1},
	}
	for _, command := range invalid {
		if _, err := service.RecordSample(context.Background(), command); err == nil {
			t.Fatalf("invalid command accepted: %#v", command)
		}
	}
	if store.called != 1 {
		t.Fatalf("invalid commands reached store %d times", store.called-1)
	}
}
