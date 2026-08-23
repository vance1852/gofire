package ash

import "testing"

func TestReleaseOrder(t *testing.T) {
	o := ReleaseOrder{LotID: 1, ApprovedBy: 2, Destination: "site", Sealed: true}
	if Confirm(o, Lot{ID: 1, Status: Released}) != nil {
		t.Fatal("release should be ready")
	}
	if Confirm(o, Lot{ID: 1, Status: Created}) == nil {
		t.Fatal("created lot released")
	}
}
func TestLedger(t *testing.T) {
	balance, err := ApplyLedger(10, []LedgerEntry{{LotID: 1, DeltaKG: 5, Reason: "add"}, {LotID: 1, DeltaKG: -3, Reason: "ship"}})
	if err != nil || balance != 12 {
		t.Fatal("ledger failed")
	}
}
