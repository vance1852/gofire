package maintenance

import "fmt"

type Meter struct {
	Asset             string
	Reading, Previous float64
}

func (m Meter) Validate() error {
	if m.Asset == "" || m.Reading < 0 || m.Previous < 0 || m.Reading < m.Previous {
		return fmt.Errorf("meter reading invalid")
	}
	return nil
}
func (m Meter) Delta() float64 { return m.Reading - m.Previous }
