package dispatch

import "testing"

func TestTransportPermit(t *testing.T) {
	p := TransportPermit{Number: "P", Carrier: "C", Valid: true, MaxKG: 100}
	if p.Validate() != nil || !p.Allows(50) || p.Allows(101) {
		t.Fatal("permit failed")
	}
}
