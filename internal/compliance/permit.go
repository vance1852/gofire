package compliance

import (
	"fmt"
	"strings"
	"time"
)

type Permit struct {
	Number          string
	Pollutants      []string
	Issued, Expires time.Time
	Active          bool
}

func (p Permit) Validate(now time.Time) error {
	if strings.TrimSpace(p.Number) == "" || len(p.Pollutants) == 0 {
		return fmt.Errorf("permit is incomplete")
	}
	if p.Expires.Before(p.Issued) || now.Before(p.Issued) || !now.Before(p.Expires) {
		return fmt.Errorf("permit is not valid")
	}
	if !p.Active {
		return fmt.Errorf("permit is inactive")
	}
	return nil
}
func (p Permit) Covers(pollutant string) bool {
	for _, v := range p.Pollutants {
		if v == pollutant {
			return true
		}
	}
	return false
}
func Expiring(permis []Permit, now time.Time, within time.Duration) []Permit {
	out := make([]Permit, 0)
	for _, p := range permis {
		if p.Expires.After(now) && p.Expires.Sub(now) <= within {
			out = append(out, p)
		}
	}
	return out
}
