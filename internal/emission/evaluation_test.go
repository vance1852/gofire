package emission

import "testing"

func TestEvaluateExceeded(t *testing.T) {
	v, err := Evaluate(Sample{Pollutant: "NOx", Unit: "mg/Nm3", Value: 101, Limit: 100})
	if err != nil || v != Exceeded {
		t.Fatalf("got %s %v", v, err)
	}
}
func TestEvaluateWithinLimit(t *testing.T) {
	v, err := Evaluate(Sample{Pollutant: "NOx", Unit: "mg/Nm3", Value: 99, Limit: 100})
	if err != nil || v != WithinLimit {
		t.Fatalf("got %s %v", v, err)
	}
}
