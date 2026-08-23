package ash

import "testing"

func TestFailedStabilizationQuarantines(t *testing.T) {
	lot, _ := Start(Lot{Status: Created})
	lot, err := Release(lot, false)
	if err != nil || lot.Status != Quarantined {
		t.Fatalf("got %#v %v", lot, err)
	}
}
