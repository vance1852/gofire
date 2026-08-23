package platform

import "testing"

func TestRuntimePolicy(t *testing.T) {
	p := RuntimePolicy{ShutdownSeconds: 5, RequestTimeoutSeconds: 2}
	if p.Validate() != nil || p.ShutdownMillis() != 5000 || p.RequestMillis() != 2000 {
		t.Fatal("runtime policy failed")
	}
}
