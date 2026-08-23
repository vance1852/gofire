package worker

import (
	"context"
	"github.com/vance1852/gofire/internal/repository"
	"testing"
)

func TestRegistry(t *testing.T) {
	r := NewRegistry()
	if r.Register("x", func(context.Context, repository.Job) error { return nil }) != nil || !r.Has("x") {
		t.Fatal("registration failed")
	}
	if r.Register("x", func(context.Context, repository.Job) error { return nil }) == nil {
		t.Fatal("duplicate accepted")
	}
	if err := r.Run(context.Background(), repository.Job{Kind: "x"}); err != nil {
		t.Fatal(err)
	}
	err := r.Run(context.Background(), repository.Job{Kind: "missing"})
	if err == nil || !repository.IsPermanent(err) {
		t.Fatalf("missing handler classification: %v", err)
	}
}
