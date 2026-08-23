package platform

import "testing"

func TestVersion(t *testing.T) {
	if Version == "" || UserAgent() == "" {
		t.Fatal("version missing")
	}
}
