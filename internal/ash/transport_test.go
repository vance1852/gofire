package ash

import (
	"testing"
	"time"
)

func TestCertificate(t *testing.T) {
	now := time.Now()
	valid := Certificate{LotID: 1, Destination: "site", Permit: "P", IssuedAt: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
	if err := valid.Validate(now); err != nil {
		t.Fatal(err)
	}
	cases := []Certificate{{Destination: "x", Permit: "P", IssuedAt: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}, {LotID: 1, Permit: "P", IssuedAt: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}, {LotID: 1, Destination: "x", IssuedAt: now, ValidUntil: now}, {LotID: 1, Destination: "x", Permit: "P", IssuedAt: now.Add(-2 * time.Hour), ValidUntil: now.Add(-time.Hour)}}
	for _, c := range cases {
		if c.Validate(now) == nil {
			t.Fatalf("expected invalid %#v", c)
		}
	}
}
func TestTransportCompatibility(t *testing.T) {
	if !Compatible("fly", "sealed") || Compatible("fly", "covered") || !Compatible("bottom", "covered") {
		t.Fatal("compatibility mismatch")
	}
}
func TestMassBalance(t *testing.T) {
	if MassBalance(100, 60, 30) != nil {
		t.Fatal("valid balance rejected")
	}
	if MassBalance(100, 80, 30) == nil {
		t.Fatal("invalid balance accepted")
	}
}
