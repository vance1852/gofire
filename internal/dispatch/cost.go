package dispatch

import "fmt"

type Cost struct{ DistanceKM, FuelLiters, Rate float64 }

func (c Cost) Validate() error {
	if c.DistanceKM < 0 || c.FuelLiters < 0 || c.Rate < 0 {
		return fmt.Errorf("cost invalid")
	}
	return nil
}
func (c Cost) Total() float64 { return c.FuelLiters * c.Rate }
func (c Cost) PerKM() float64 {
	if c.DistanceKM <= 0 {
		return 0
	}
	return c.Total() / c.DistanceKM
}
