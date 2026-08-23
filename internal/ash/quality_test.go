package ash

import "testing"

func TestQuality(t *testing.T) {
	q := Quality{Chloride: 1, Moisture: 10, HeavyMetal: 2}
	if !q.ReleaseAllowed() {
		t.Fatal("quality should release")
	}
	if (Quality{Chloride: 6}).ReleaseAllowed() {
		t.Fatal("hazardous quality released")
	}
	if _, err := Blend(q, Quality{Moisture: 20}, 1, 1); err != nil {
		t.Fatal(err)
	}
}
