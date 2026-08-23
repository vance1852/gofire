package ash

import "fmt"

type StorageBin struct {
	Code, Kind         string
	CapacityKG, UsedKG float64
}

func (b StorageBin) Validate() error {
	if b.Code == "" || b.Kind == "" || b.CapacityKG <= 0 || b.UsedKG < 0 || b.UsedKG > b.CapacityKG {
		return fmt.Errorf("storage bin invalid")
	}
	return nil
}
func (b StorageBin) Available() float64 { return b.CapacityKG - b.UsedKG }
func (b StorageBin) Put(kg float64) (StorageBin, error) {
	if b.Validate() != nil || kg <= 0 || b.Available() < kg {
		return b, fmt.Errorf("storage capacity insufficient")
	}
	b.UsedKG += kg
	return b, nil
}
