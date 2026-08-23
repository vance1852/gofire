package emission

import "fmt"

type Baseline struct {
	Pollutant string
	Value     float64
	Unit      string
}

func (b Baseline) Validate() error {
	if b.Pollutant == "" || b.Unit == "" || b.Value < 0 {
		return fmt.Errorf("baseline invalid")
	}
	return nil
}
func (b Baseline) Delta(value float64) float64         { return value - b.Value }
func (b Baseline) Exceeded(value, margin float64) bool { return value > b.Value+margin }
