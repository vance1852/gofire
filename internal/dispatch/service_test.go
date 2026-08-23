package dispatch

import (
	"context"
	"testing"
)

func TestDispatchService(t *testing.T) {
	s := DispatchService{}
	m, err := s.Seal(context.Background(), Manifest{ID: 1, Status: Draft, Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	m, err = s.Send(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	m, err = s.Receive(context.Background(), m)
	if err != nil || m.Status != Delivered {
		t.Fatalf("%#v %v", m, err)
	}
}
