package plant

import "fmt"

type Furnace struct {
	Number       string
	MaxFeedKGMin float64
	Running      bool
}

func (f Furnace) Validate() error {
	if f.Number == "" || f.MaxFeedKGMin <= 0 {
		return fmt.Errorf("furnace definition is invalid")
	}
	return nil
}
func (f Furnace) CanFeed(rate float64) bool { return f.Running && rate > 0 && rate <= f.MaxFeedKGMin }
func Allocate(furnaces []Furnace, rate float64) (Furnace, error) {
	for _, f := range furnaces {
		if f.CanFeed(rate) {
			return f, nil
		}
	}
	return Furnace{}, fmt.Errorf("no furnace can accept feed rate")
}
