package compliance

import "testing"

func TestThresholds(t *testing.T) {
	tset := ThresholdSet{Warning: 10, Critical: 20}
	if tset.Validate() != nil || tset.Level(5) != "normal" || tset.Level(10) != "warning" || tset.Level(20) != "critical" {
		t.Fatal("threshold failed")
	}
}
