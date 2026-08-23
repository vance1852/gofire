package dispatch

import "testing"

func TestManifestSealRejectsRepeat(t *testing.T) {
	manifest, err := Seal(Manifest{ID: 1, Status: Draft, Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Seal(manifest); err == nil {
		t.Fatal("sealed manifest was accepted again")
	}
}
