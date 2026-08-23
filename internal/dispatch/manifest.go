package dispatch

import "fmt"

type Status string

const (
	Draft     Status = "draft"
	Sealed    Status = "sealed"
	InTransit Status = "in_transit"
	Delivered Status = "delivered"
	Voided    Status = "voided"
)

type Manifest struct {
	ID      int64
	Status  Status
	Version int64
}

func Seal(m Manifest) (Manifest, error) {
	if m.Status != Draft {
		return m, fmt.Errorf("manifest is not draft")
	}
	m.Status = Sealed
	m.Version++
	return m, nil
}
func Dispatch(m Manifest) (Manifest, error) {
	if m.Status != Sealed {
		return m, fmt.Errorf("manifest is not sealed")
	}
	m.Status = InTransit
	m.Version++
	return m, nil
}
func Deliver(m Manifest) (Manifest, error) {
	if m.Status != InTransit {
		return m, fmt.Errorf("manifest is not in transit")
	}
	m.Status = Delivered
	m.Version++
	return m, nil
}
