package burn

import (
	"fmt"
	"time"
)

type Status string

const (
	Queued    Status = "queued"
	Feeding   Status = "feeding"
	Burning   Status = "burning"
	Cooling   Status = "cooling"
	Completed Status = "completed"
	Aborted   Status = "aborted"
)

var transitions = map[Status]map[Status]bool{Queued: {Feeding: true, Burning: true, Aborted: true}, Feeding: {Burning: true, Aborted: true}, Burning: {Cooling: true, Aborted: true}, Cooling: {Completed: true, Aborted: true}, Completed: {}, Aborted: {}}

type Batch struct {
	ID                     int64
	Status                 Status
	Version                int64
	StartedAt, CompletedAt *time.Time
}

func Advance(b Batch, next Status, now time.Time) (Batch, error) {
	if !transitions[b.Status][next] {
		return b, fmt.Errorf("%s -> %s: invalid state transition", b.Status, next)
	}
	b.Status = next
	b.Version++
	if next == Burning {
		b.StartedAt = &now
	}
	if next == Completed {
		b.CompletedAt = &now
	}
	return b, nil
}
