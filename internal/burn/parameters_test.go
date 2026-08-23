package burn

import (
	"testing"
	"time"
)

func TestParametersValidation(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		p    Parameters
		ok   bool
	}{{"valid", Parameters{TemperatureC: 900, OxygenPercent: 8, FeedRateKGMin: 20, SampledAt: now}, true}, {"cold", Parameters{TemperatureC: 600, OxygenPercent: 8, FeedRateKGMin: 20, SampledAt: now}, false}, {"hot", Parameters{TemperatureC: 1400, OxygenPercent: 8, FeedRateKGMin: 20, SampledAt: now}, false}, {"low oxygen", Parameters{TemperatureC: 900, OxygenPercent: 1, FeedRateKGMin: 20, SampledAt: now}, false}, {"high oxygen", Parameters{TemperatureC: 900, OxygenPercent: 20, FeedRateKGMin: 20, SampledAt: now}, false}, {"no feed", Parameters{TemperatureC: 900, OxygenPercent: 8, SampledAt: now}, false}, {"no time", Parameters{TemperatureC: 900, OxygenPercent: 8, FeedRateKGMin: 20}, false}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if (tc.p.Validate() == nil) != tc.ok {
				t.Fatal("unexpected validation")
			}
		})
	}
}
func TestAverageParameters(t *testing.T) {
	now := time.Now()
	out, err := Average([]Parameters{{TemperatureC: 800, OxygenPercent: 6, FeedRateKGMin: 10, SampledAt: now}, {TemperatureC: 1000, OxygenPercent: 10, FeedRateKGMin: 20, SampledAt: now.Add(time.Minute)}})
	if err != nil || out.TemperatureC != 900 || out.OxygenPercent != 8 || out.FeedRateKGMin != 15 {
		t.Fatalf("%#v %v", out, err)
	}
	if !out.Stable() {
		t.Fatal("average should be stable")
	}
}
func TestAdvanceAllPaths(t *testing.T) {
	paths := [][]Status{{Feeding, Burning, Cooling, Completed}, {Feeding, Aborted}, {Aborted}}
	for _, path := range paths {
		b := Batch{Status: Queued}
		for _, next := range path {
			var err error
			b, err = Advance(b, next, time.Now())
			if err != nil {
				t.Fatal(err)
			}
		}
		if b.Status != path[len(path)-1] {
			t.Fatal("wrong final status")
		}
	}
}
