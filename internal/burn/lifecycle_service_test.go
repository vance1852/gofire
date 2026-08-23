package burn

import (
	"context"
	"errors"
	"testing"
	"time"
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

func TestRepositoryRejectsTerminalTransitionWithoutDroppingEvent(t *testing.T) {
	actorID := int64(7)
	event := Event{Type: "safety_shutdown", Payload: []byte(`{"reason":"furnace pressure"}`), At: time.Now(), ActorID: &actorID}
	for _, status := range []Status{Completed, Aborted} {
		err := (Repository{}).Transition(context.Background(), 1, 1, status, event.At, event)
		if !errors.Is(err, ErrLifecycleCommandRequired) {
			t.Fatalf("terminal transition %s error=%v", status, err)
		}
	}
}

func TestLifecycleServiceRejectsMissingRepository(t *testing.T) {
	_, err := (LifecycleService{}).RaiseAlarm(context.Background(), 1, 1, "PRESSURE", Critical, "pressure is high")
	if err == nil {
		t.Fatal("expected missing repository error")
	}
}
