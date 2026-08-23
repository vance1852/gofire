package ash

import (
	"fmt"
	"strings"
	"time"
)

type Certificate struct {
	LotID               int64
	Destination, Permit string
	IssuedAt            time.Time
	ValidUntil          time.Time
}

func (c Certificate) Validate(now time.Time) error {
	if c.LotID <= 0 || strings.TrimSpace(c.Destination) == "" || strings.TrimSpace(c.Permit) == "" {
		return fmt.Errorf("certificate fields are incomplete")
	}
	if c.IssuedAt.IsZero() || !c.ValidUntil.After(c.IssuedAt) {
		return fmt.Errorf("certificate validity is invalid")
	}
	if now.Before(c.IssuedAt) || !now.Before(c.ValidUntil) {
		return fmt.Errorf("certificate is expired")
	}
	return nil
}
func Compatible(kind, transport string) bool {
	return map[string]map[string]bool{"fly": {"sealed": true}, "bottom": {"covered": true, "sealed": true}}[kind][transport]
}
func MassBalance(input, bottom, fly float64) error {
	if input <= 0 || bottom < 0 || fly < 0 {
		return fmt.Errorf("invalid mass values")
	}
	if bottom+fly > input*1.05 {
		return fmt.Errorf("ash mass exceeds expected balance")
	}
	return nil
}
