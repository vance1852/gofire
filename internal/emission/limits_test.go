package emission

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRepositoryRejectsInvalidUnitBeforeWrite(t *testing.T) {
	_, err := (Repository{}).Record(context.Background(), 1, Sample{Pollutant: "NOx", Unit: "ppm", Value: 10, Limit: 100}, time.Now())
	if !errors.Is(err, ErrInvalidUnit) {
		t.Fatalf("invalid unit error = %v", err)
	}
}
