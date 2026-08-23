package ash

import "fmt"

type Status string

const (
	Created     Status = "created"
	Stabilizing Status = "stabilizing"
	Released    Status = "released"
	Quarantined Status = "quarantined"
)

type Lot struct {
	ID     int64
	Status Status
}

func Start(l Lot) (Lot, error) {
	if l.Status != Created {
		return l, fmt.Errorf("ash lot is not ready")
	}
	l.Status = Stabilizing
	return l, nil
}
func Release(l Lot, passed bool) (Lot, error) {
	if l.Status != Stabilizing {
		return l, fmt.Errorf("ash lot is not stabilizing")
	}
	if !passed {
		l.Status = Quarantined
		return l, nil
	}
	l.Status = Released
	return l, nil
}
