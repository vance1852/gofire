package emission

import "testing"

func TestTrend(t *testing.T) {
	tr := Trend{Values: []float64{1, 2, 3}}
	if tr.Validate() != nil || !tr.Rising() || tr.Delta() != 2 || tr.Peak() != 3 {
		t.Fatal("trend failed")
	}
	if (Trend{}).Validate() == nil {
		t.Fatal("short trend accepted")
	}
}
func TestDataQuality(t *testing.T) {
	q := DataQuality{Missing: 1}
	if !q.Usable(10) || q.Score(10) != .9 {
		t.Fatal("quality score failed")
	}
}
