package ash

import (
	"testing"
	"time"
)

func TestSampling(t *testing.T) {
	now := time.Now()
	s := Sample{LotID: 1, Quality: Quality{Moisture: 10}, CollectedAt: now, CollectedBy: 1}
	if s.Validate() != nil || !SampleFresh(s, now.Add(time.Minute), 2*time.Hour) {
		t.Fatal("sample invalid")
	}
	if CompareSamples(s, Sample{Quality: Quality{Moisture: 20}}) >= 0 {
		t.Fatal("comparison mismatch")
	}
}
