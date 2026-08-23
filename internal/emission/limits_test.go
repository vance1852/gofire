package emission

import (
	"context"
	"errors"
	"testing"
)

func TestRepositoryRejectsInvalidUnitBeforeWrite(t *testing.T) {
	_, err := (MonitorService{Store: Repository{}}).RecordSample(context.Background(), RecordCommand{
		Actor:      Actor{UserID: 1, PlantID: 1, Role: "compliance"},
		BatchID:    1,
		RequestID:  "invalid-unit-request",
		RequestKey: "invalid-unit",
		Pollutant:  "NOx",
		Unit:       "ppm",
		Value:      10,
	})
	if !errors.Is(err, ErrInvalidUnit) {
		t.Fatalf("invalid unit error = %v", err)
	}
}
