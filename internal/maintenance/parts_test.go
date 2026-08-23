package maintenance

import "testing"

func TestParts(t *testing.T) {
	parts := []Part{{Code: "bolt", Quantity: 5}, {Code: "seal", Quantity: 1, Critical: true}}
	if ReserveParts(parts, map[string]int{"bolt": 3, "seal": 1}) != nil || len(CriticalParts(parts)) != 1 {
		t.Fatal("parts failed")
	}
	if ReserveParts(parts, map[string]int{"bolt": 6}) == nil {
		t.Fatal("short stock accepted")
	}
}
func TestRisk(t *testing.T) {
	r := Risk{Probability: 4, Impact: 5}
	if r.Validate() != nil || r.Score() != 20 || r.Level() != "high" {
		t.Fatal("risk failed")
	}
}
