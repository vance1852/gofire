package dispatch

import "fmt"

type FleetCapacity struct {
	Vehicles    int
	AvailableKG float64
}

func (c FleetCapacity) Validate() error {
	if c.Vehicles < 0 || c.AvailableKG < 0 {
		return fmt.Errorf("fleet capacity invalid")
	}
	return nil
}
func (c FleetCapacity) CanCarry(kg float64) bool {
	return kg > 0 && c.AvailableKG >= kg && c.Vehicles > 0
}
func (c FleetCapacity) Allocate(kg float64) (FleetCapacity, error) {
	if !c.CanCarry(kg) {
		return c, fmt.Errorf("fleet capacity unavailable")
	}
	c.AvailableKG -= kg
	return c, nil
}
