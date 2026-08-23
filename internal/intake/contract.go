package intake

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

var ErrInvalidWeight = errors.New("invalid weighing")

type Contract struct {
	ID, PlantID        int64
	Supplier, PermitNo string
	MaxDailyKG         float64
	Active             bool
}
type DeliveryInput struct {
	ExternalRef                          string
	DeclaredKG                           float64
	ArrivalWindowStart, ArrivalWindowEnd time.Time
}

func (c Contract) Validate() error {
	if c.PlantID <= 0 || strings.TrimSpace(c.Supplier) == "" || strings.TrimSpace(c.PermitNo) == "" || c.MaxDailyKG <= 0 || math.IsNaN(c.MaxDailyKG) {
		return fmt.Errorf("contract fields are invalid")
	}
	return nil
}
func (c Contract) Accepts(in DeliveryInput) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if !c.Active {
		return fmt.Errorf("contract is inactive")
	}
	if strings.TrimSpace(in.ExternalRef) == "" || in.DeclaredKG <= 0 {
		return ErrInvalidWeight
	}
	if in.DeclaredKG > c.MaxDailyKG {
		return fmt.Errorf("declared weight exceeds daily contract capacity")
	}
	if !in.ArrivalWindowEnd.After(in.ArrivalWindowStart) {
		return fmt.Errorf("arrival window is invalid")
	}
	return nil
}
func (d Delivery) CanTransition(next Status) bool {
	return map[Status]map[Status]bool{Scheduled: {Arrived: true, Cancelled: true}, Arrived: {Accepted: true, Rejected: true, Cancelled: true}, Accepted: {}, Rejected: {}, Cancelled: {}}[d.Status][next]
}
func (d Delivery) Transition(next Status) (Delivery, error) {
	if !d.CanTransition(next) {
		return d, fmt.Errorf("delivery %s -> %s is invalid", d.Status, next)
	}
	d.Status = next
	d.Version++
	return d, nil
}
