package worker

import (
	"testing"
	"time"
)

func TestWorkerWindow(t *testing.T) {
	now := time.Now()
	w := Window{Start: now, End: now.Add(time.Hour)}
	if !w.Contains(now.Add(time.Minute)) || w.Duration() != time.Hour {
		t.Fatal("window failed")
	}
}
