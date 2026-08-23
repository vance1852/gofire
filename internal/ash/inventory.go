package ash

import "fmt"

type Inventory struct{ BottomKG, FlyKG, QuarantinedKG float64 }

func (i Inventory) Total() float64 { return i.BottomKG + i.FlyKG + i.QuarantinedKG }
func (i Inventory) Validate() error {
	if i.BottomKG < 0 || i.FlyKG < 0 || i.QuarantinedKG < 0 {
		return fmt.Errorf("inventory cannot be negative")
	}
	return nil
}
func (i *Inventory) Add(kind string, kg float64) error {
	if kg <= 0 {
		return fmt.Errorf("quantity must be positive")
	}
	switch kind {
	case "bottom":
		i.BottomKG += kg
	case "fly":
		i.FlyKG += kg
	case "quarantined":
		i.QuarantinedKG += kg
	default:
		return fmt.Errorf("unknown ash kind")
	}
	return nil
}
func (i *Inventory) Remove(kind string, kg float64) error {
	if kg <= 0 {
		return fmt.Errorf("quantity must be positive")
	}
	switch kind {
	case "bottom":
		if i.BottomKG < kg {
			return fmt.Errorf("bottom ash insufficient")
		}
		i.BottomKG -= kg
	case "fly":
		if i.FlyKG < kg {
			return fmt.Errorf("fly ash insufficient")
		}
		i.FlyKG -= kg
	case "quarantined":
		if i.QuarantinedKG < kg {
			return fmt.Errorf("quarantined ash insufficient")
		}
		i.QuarantinedKG -= kg
	default:
		return fmt.Errorf("unknown ash kind")
	}
	return nil
}
