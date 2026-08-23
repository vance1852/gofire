package emission

import "fmt"

type Trend struct{ Values []float64 }

func (t Trend) Validate() error {
	if len(t.Values) < 2 {
		return fmt.Errorf("trend needs at least two values")
	}
	return nil
}
func (t Trend) Rising() bool {
	if len(t.Values) < 2 {
		return false
	}
	return t.Values[len(t.Values)-1] > t.Values[0]
}
func (t Trend) Delta() float64 {
	if len(t.Values) < 2 {
		return 0
	}
	return t.Values[len(t.Values)-1] - t.Values[0]
}
func (t Trend) Peak() float64 {
	peak := 0.0
	for _, v := range t.Values {
		if v > peak {
			peak = v
		}
	}
	return peak
}
