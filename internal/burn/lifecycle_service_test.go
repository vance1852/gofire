package burn

import (
	"context"
	"errors"
	"testing"
)

func TestLifecycleServiceStopsBeforeRepositoryOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service := LifecycleService{Repository: Repository{}}
	_, err := service.Complete(ctx, 1, 1, 1)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("completion error=%v", err)
	}
	_, _, err = service.Abort(ctx, 1, 1, 1, "shutdown")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("abort error=%v", err)
	}
}

func TestLifecycleServiceRejectsMissingRepository(t *testing.T) {
	_, err := (LifecycleService{}).RaiseAlarm(context.Background(), 1, 1, "PRESSURE", Critical, "pressure is high")
	if err == nil {
		t.Fatal("expected missing repository error")
	}
}
