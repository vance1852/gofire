package burn

import (
	"context"
	"testing"
	"time"
)

type fakeTransition struct{ called bool }

func (f *fakeTransition) Transition(context.Context, int64, int64, Status, time.Time, Event) error {
	f.called = true
	return nil
}
func TestBatchServiceMove(t *testing.T) {
	repo := &fakeTransition{}
	s := BatchService{Repository: repo, Clock: func() time.Time { return time.Unix(1, 0) }}
	b, err := s.Move(context.Background(), Batch{ID: 1, Status: Queued, Version: 1}, Feeding, nil)
	if err != nil || b.Status != Feeding || !repo.called {
		t.Fatalf("%#v %v", b, err)
	}
}
func TestBatchServiceCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := (BatchService{}).Move(ctx, Batch{Status: Queued}, Feeding, nil)
	if err == nil {
		t.Fatal("expected cancellation")
	}
}
