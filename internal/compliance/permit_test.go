package compliance

import (
	"testing"
	"time"
)

func TestPermit(t *testing.T) {
	now := time.Now()
	p := Permit{Number: "P", Pollutants: []string{"NOx"}, Issued: now.Add(-time.Hour), Expires: now.Add(time.Hour), Active: true}
	if err := p.Validate(now); err != nil {
		t.Fatal(err)
	}
	if !p.Covers("NOx") || p.Covers("SO2") {
		t.Fatal("pollutant coverage mismatch")
	}
	for _, bad := range []Permit{{Pollutants: []string{"NOx"}, Issued: now.Add(-time.Hour), Expires: now.Add(time.Hour), Active: true}, {Number: "P", Pollutants: []string{"NOx"}, Issued: now.Add(time.Hour), Expires: now, Active: true}, {Number: "P", Pollutants: []string{"NOx"}, Issued: now.Add(-2 * time.Hour), Expires: now.Add(-time.Hour), Active: true}} {
		if bad.Validate(now) == nil {
			t.Fatal("invalid permit accepted")
		}
	}
}
func TestExpiring(t *testing.T) {
	now := time.Now()
	items := []Permit{{Number: "soon", Expires: now.Add(time.Hour)}, {Number: "later", Expires: now.Add(48 * time.Hour)}}
	if len(Expiring(items, now, 2*time.Hour)) != 1 {
		t.Fatal("expiring filter mismatch")
	}
}
