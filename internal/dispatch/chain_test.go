package dispatch

import (
	"testing"
	"time"
)

func TestCheckpointChain(t *testing.T) {
	now := time.Now()
	chain, err := AppendCheckpoint(nil, Checkpoint{Location: "plant", ArrivedAt: now, SignedBy: "a"})
	if err != nil {
		t.Fatal(err)
	}
	chain, err = AppendCheckpoint(chain, Checkpoint{Location: "transfer", ArrivedAt: now.Add(time.Hour), SignedBy: "b"})
	if err != nil || !Completed(chain, []string{"plant", "transfer"}) {
		t.Fatalf("%#v %v", chain, err)
	}
	if _, err = AppendCheckpoint(chain, Checkpoint{Location: "late", ArrivedAt: now, SignedBy: "c"}); err == nil {
		t.Fatal("expected ordering error")
	}
}
func TestManifestTransitions(t *testing.T) {
	m := Manifest{Status: Draft}
	for _, next := range []func(Manifest) (Manifest, error){Seal, Dispatch, Deliver} {
		var err error
		m, err = next(m)
		if err != nil {
			t.Fatal(err)
		}
	}
	if m.Status != Delivered || m.Version != 3 {
		t.Fatalf("%#v", m)
	}
}
