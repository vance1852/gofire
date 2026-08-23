package dispatch

import "fmt"

type TransportPermit struct {
	Number, Carrier string
	Valid           bool
	MaxKG           float64
}

func (p TransportPermit) Validate() error {
	if p.Number == "" || p.Carrier == "" || p.MaxKG <= 0 {
		return fmt.Errorf("transport permit invalid")
	}
	return nil
}
func (p TransportPermit) Allows(kg float64) bool {
	return p.Valid && p.Validate() == nil && kg > 0 && kg <= p.MaxKG
}
