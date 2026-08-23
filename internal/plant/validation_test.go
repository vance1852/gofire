package plant

import "testing"

func TestPlantValidation(t *testing.T) {
	for _, tc := range []struct {
		value string
		ok    bool
	}{{"BJ-01", true}, {"A", false}, {"", false}, {"bj-01", false}, {"BJ/01", false}} {
		if (ValidateCode(tc.value) == nil) != tc.ok {
			t.Fatalf("%q", tc.value)
		}
	}
	if ValidateTimezone("") == nil {
		t.Fatal("empty timezone accepted")
	}
}
func TestAllocateFurnace(t *testing.T) {
	f, err := Allocate([]Furnace{{Number: "1", MaxFeedKGMin: 10, Running: false}, {Number: "2", MaxFeedKGMin: 20, Running: true}}, 15)
	if err != nil || f.Number != "2" {
		t.Fatalf("%#v %v", f, err)
	}
	if _, err = Allocate(nil, 1); err == nil {
		t.Fatal("expected allocation error")
	}
}
