package burn

import "fmt"

type Emergency struct {
	Code, Reason string
	Active       bool
	Severity     int
}

func (e Emergency) Validate() error {
	if e.Code == "" || e.Reason == "" || e.Severity < 1 || e.Severity > 5 {
		return fmt.Errorf("emergency invalid")
	}
	return nil
}
func (e Emergency) RequiresShutdown() bool { return e.Active && e.Severity >= 4 }
func ClearEmergency(e Emergency) Emergency { e.Active = false; return e }
