package ash

import "fmt"

type ReleaseOrder struct {
	LotID       int64
	ApprovedBy  int64
	Destination string
	Sealed      bool
}

func (o ReleaseOrder) Validate() error {
	if o.LotID <= 0 || o.ApprovedBy <= 0 || o.Destination == "" || !o.Sealed {
		return fmt.Errorf("release order invalid")
	}
	return nil
}
func (o ReleaseOrder) Ready(lot Lot) bool {
	return o.Validate() == nil && lot.ID == o.LotID && lot.Status == Released
}
func Confirm(o ReleaseOrder, lot Lot) error {
	if !o.Ready(lot) {
		return fmt.Errorf("release not ready")
	}
	return nil
}
