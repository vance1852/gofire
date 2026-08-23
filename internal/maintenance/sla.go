package maintenance

import (
	"fmt"
	"time"
)

type SLA struct {
	Priority          Status
	Response, Restore time.Duration
}

func DefaultSLA(priority Status) SLA {
	switch priority {
	case "critical":
		return SLA{Priority: priority, Response: 15 * time.Minute, Restore: 4 * time.Hour}
	case "high":
		return SLA{Priority: priority, Response: 1 * time.Hour, Restore: 12 * time.Hour}
	case "normal":
		return SLA{Priority: priority, Response: 4 * time.Hour, Restore: 48 * time.Hour}
	default:
		return SLA{Priority: priority, Response: 24 * time.Hour, Restore: 7 * 24 * time.Hour}
	}
}
func CheckDeadline(created, now time.Time, sla SLA) error {
	if created.IsZero() || now.Before(created) {
		return fmt.Errorf("invalid maintenance timestamps")
	}
	if now.Sub(created) > sla.Restore {
		return fmt.Errorf("maintenance restore deadline exceeded")
	}
	return nil
}
func Escalate(w WorkOrder, now time.Time, sla SLA) (WorkOrder, error) {
	if err := CheckDeadline(time.Now().Add(-sla.Restore/2), now, sla); err != nil {
		return w, err
	}
	if w.Status == Open {
		w.Status = Assigned
		w.Version++
	}
	return w, nil
}
