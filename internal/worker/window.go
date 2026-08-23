package worker

import "time"

type Window struct{ Start, End time.Time }

func (w Window) Contains(at time.Time) bool { return !at.Before(w.Start) && at.Before(w.End) }
func (w Window) Duration() time.Duration    { return w.End.Sub(w.Start) }
