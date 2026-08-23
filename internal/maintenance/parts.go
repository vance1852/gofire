package maintenance

import "fmt"

type Part struct {
	Code     string
	Quantity int
	Critical bool
}

func (p Part) Validate() error {
	if p.Code == "" || p.Quantity < 0 {
		return fmt.Errorf("part invalid")
	}
	return nil
}
func ReserveParts(parts []Part, required map[string]int) error {
	stock := map[string]int{}
	for _, p := range parts {
		if err := p.Validate(); err != nil {
			return err
		}
		stock[p.Code] += p.Quantity
	}
	for code, quantity := range required {
		if stock[code] < quantity {
			return fmt.Errorf("part %s insufficient", code)
		}
	}
	return nil
}
func CriticalParts(parts []Part) []Part {
	out := make([]Part, 0)
	for _, p := range parts {
		if p.Critical {
			out = append(out, p)
		}
	}
	return out
}
