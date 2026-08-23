package worker

import (
	"fmt"
	"sync"
	"time"
)

type Checkpoint struct {
	mu    sync.Mutex
	Last  time.Time
	Count int
}

func (c *Checkpoint) Mark(at time.Time) error {
	if at.IsZero() {
		return fmt.Errorf("checkpoint time required")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.Last.IsZero() && at.Before(c.Last) {
		return fmt.Errorf("checkpoint moved backwards")
	}
	c.Last = at
	c.Count++
	return nil
}
func (c *Checkpoint) Snapshot() (time.Time, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Last, c.Count
}
