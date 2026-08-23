package burn

import (
	"fmt"
	"time"
)

type AlarmLevel string

const (
	Info     AlarmLevel = "info"
	Warning  AlarmLevel = "warning"
	Critical AlarmLevel = "critical"
)

type Alarm struct {
	ID        int64
	BatchID   int64
	Code      string
	Level     AlarmLevel
	Message   string
	RaisedAt  time.Time
	RaisedBy  int64
	ClearedAt *time.Time
	ClearedBy *int64
	Version   int64
}

func (a Alarm) Active() bool { return a.ClearedAt == nil }
func Raise(code string, level AlarmLevel, message string, at time.Time) (Alarm, error) {
	if code == "" || message == "" || at.IsZero() {
		return Alarm{}, fmt.Errorf("alarm fields are required")
	}
	if level != Info && level != Warning && level != Critical {
		return Alarm{}, fmt.Errorf("alarm level is invalid")
	}
	return Alarm{Code: code, Level: level, Message: message, RaisedAt: at}, nil
}
func (a Alarm) Clear(at time.Time) (Alarm, error) {
	if !a.Active() {
		return a, fmt.Errorf("alarm already cleared")
	}
	if at.Before(a.RaisedAt) {
		return a, fmt.Errorf("clear time precedes raise")
	}
	a.ClearedAt = &at
	return a, nil
}
func SafetyWindow(start, end time.Time) bool {
	return end.After(start) && end.Sub(start) <= 24*time.Hour
}
func RequireCriticalClear(alarms []Alarm) error {
	for _, a := range alarms {
		if a.Active() && a.Level == Critical {
			return fmt.Errorf("critical alarm %s remains active", a.Code)
		}
	}
	return nil
}
