package worker

import (
	"testing"
	"time"
)

func TestPolicy(t *testing.T) {
	p := Policy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: time.Minute}
	if p.Validate() != nil || !p.Next(1, time.Unix(0, 0)).After(time.Unix(0, 0)) || !p.Terminal(3) {
		t.Fatal("policy mismatch")
	}
}
