package repository

import "testing"

func TestVersioned(t *testing.T) {
	v := Versioned{Version: 1}
	if v.Validate() != nil || v.Next().Version != 2 || !SameVersion(v, v) {
		t.Fatal("version failed")
	}
}
