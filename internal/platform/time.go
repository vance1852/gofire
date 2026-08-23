package platform

import "time"

type Clock interface{ Now() time.Time }
type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

type FixedClock struct{ Value time.Time }

func (c FixedClock) Now() time.Time { return c.Value }
func StartOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
func EndOfDay(t time.Time) time.Time { return StartOfDay(t).Add(24 * time.Hour) }
