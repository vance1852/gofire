package dispatch

import (
	"fmt"
	"strings"
	"time"
)

type Checkpoint struct {
	Location  string
	ArrivedAt time.Time
	SignedBy  string
}

func (c Checkpoint) Valid() error {
	if strings.TrimSpace(c.Location) == "" || strings.TrimSpace(c.SignedBy) == "" || c.ArrivedAt.IsZero() {
		return fmt.Errorf("checkpoint is incomplete")
	}
	return nil
}
func AppendCheckpoint(chain []Checkpoint, next Checkpoint) ([]Checkpoint, error) {
	if err := next.Valid(); err != nil {
		return nil, err
	}
	out := append([]Checkpoint(nil), chain...)
	if len(out) > 0 && !next.ArrivedAt.After(out[len(out)-1].ArrivedAt) {
		return nil, fmt.Errorf("checkpoint time must increase")
	}
	return append(out, next), nil
}
func Completed(chain []Checkpoint, required []string) bool {
	seen := map[string]bool{}
	for _, c := range chain {
		seen[c.Location] = true
	}
	for _, location := range required {
		if !seen[location] {
			return false
		}
	}
	return true
}
