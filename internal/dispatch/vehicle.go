package dispatch

import "fmt"

type Vehicle struct {
	Plate      string
	CapacityKG float64
	Available  bool
	Driver     string
}

func (v Vehicle) Validate() error {
	if v.Plate == "" || v.CapacityKG <= 0 || v.Driver == "" {
		return fmt.Errorf("vehicle fields invalid")
	}
	return nil
}
func SelectVehicle(vehicles []Vehicle, kg float64) (Vehicle, error) {
	for _, v := range vehicles {
		if v.Available && v.CapacityKG >= kg && v.Validate() == nil {
			return v, nil
		}
	}
	return Vehicle{}, fmt.Errorf("no vehicle can carry load")
}
func ReserveVehicle(v Vehicle) (Vehicle, error) {
	if !v.Available {
		return v, fmt.Errorf("vehicle unavailable")
	}
	v.Available = false
	return v, nil
}
func ReleaseVehicle(v Vehicle) Vehicle { v.Available = true; return v }
