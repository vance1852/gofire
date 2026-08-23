package intake

import (
	"fmt"
	"sort"
	"time"
)

type Slot struct {
	Start, End time.Time
	ReservedKG float64
	CapacityKG float64
}

func (s Slot) Validate() error {
	if !s.End.After(s.Start) {
		return fmt.Errorf("slot end must be after start")
	}
	if s.CapacityKG <= 0 {
		return fmt.Errorf("slot capacity must be positive")
	}
	if s.ReservedKG < 0 || s.ReservedKG > s.CapacityKG {
		return fmt.Errorf("slot reservation is outside capacity")
	}
	return nil
}
func (s Slot) Remaining() float64 { return s.CapacityKG - s.ReservedKG }
func Reserve(slots []Slot, when time.Time, kg float64) ([]Slot, error) {
	if kg <= 0 {
		return nil, ErrInvalidWeight
	}
	copySlots := append([]Slot(nil), slots...)
	sort.Slice(copySlots, func(i, j int) bool { return copySlots[i].Start.Before(copySlots[j].Start) })
	for i := range copySlots {
		if !when.Before(copySlots[i].Start) && when.Before(copySlots[i].End) && copySlots[i].Remaining() >= kg {
			copySlots[i].ReservedKG += kg
			return copySlots, nil
		}
	}
	return nil, fmt.Errorf("no intake capacity available")
}
func Release(slots []Slot, when time.Time, kg float64) []Slot {
	out := append([]Slot(nil), slots...)
	for i := range out {
		if !when.Before(out[i].Start) && when.Before(out[i].End) {
			out[i].ReservedKG -= kg
			if out[i].ReservedKG < 0 {
				out[i].ReservedKG = 0
			}
			break
		}
	}
	return out
}
func MergeSlots(slots []Slot) []Slot {
	out := make([]Slot, 0, len(slots))
	for _, slot := range slots {
		if len(out) > 0 && out[len(out)-1].End.Equal(slot.Start) && out[len(out)-1].CapacityKG == slot.CapacityKG {
			out[len(out)-1].End = slot.End
			out[len(out)-1].ReservedKG += slot.ReservedKG
		} else {
			out = append(out, slot)
		}
	}
	return out
}
