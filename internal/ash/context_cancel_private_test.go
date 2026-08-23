package ash

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/vance1852/gofire/internal/repository"
)

func TestStabilizationHandlerPropagatesCancellationToGateway(t *testing.T) {
	db := ashIntegrationDB(t)
	fixture := createAshFixture(t, db)
	store := &Repository{DB: db}
	base := time.Now().UTC().Add(-time.Minute)
	lotID, err := store.Create(context.Background(), fixture.batchID, "fly", 75)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.QueueStabilization(context.Background(), lotID, base); err != nil {
		t.Fatal(err)
	}
	job, err := (repository.Jobs{DB: db}).ClaimKind(context.Background(), StabilizationJobKind, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseCall := func() { releaseOnce.Do(func() { close(release) }) }
	handler := StabilizationHandler{
		Store: store,
		Clock: func() time.Time { return base },
		Stabilizer: StabilizerFunc(func(callCtx context.Context, _ int64, _ int) error {
			close(started)
			select {
			case <-callCtx.Done():
				return callCtx.Err()
			case <-release:
				return errors.New("test gateway released")
			}
		}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- handler.Handle(ctx, job) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		releaseCall()
		t.Fatal("stabilization call did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("handler error=%v", err)
		}
	case <-time.After(time.Second):
		releaseCall()
		<-done
		t.Fatal("stabilization handler did not stop after cancellation")
	}
}
