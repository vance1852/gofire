package dispatch

import "testing"

func TestManifestLifecycle(t *testing.T) {
	m := Manifest{Status: Draft}
	var err error
	m, err = Seal(m)
	if err != nil {
		t.Fatal(err)
	}
	m, err = Dispatch(m)
	if err != nil {
		t.Fatal(err)
	}
	m, err = Deliver(m)
	if err != nil || m.Status != Delivered {
		t.Fatalf("got %#v %v", m, err)
	}
}
