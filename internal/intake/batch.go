package intake

import (
	"fmt"
	"sort"
	"time"
)

type BatchItem struct {
	Ref      string
	KG       float64
	Accepted bool
	Reason   string
}
type BatchResult struct {
	Items                  []BatchItem
	AcceptedKG, RejectedKG float64
}

func ValidateBatch(items []BatchItem) error {
	if len(items) == 0 {
		return fmt.Errorf("batch cannot be empty")
	}
	seen := map[string]bool{}
	for _, item := range items {
		if item.Ref == "" || seen[item.Ref] {
			return fmt.Errorf("duplicate or empty delivery reference")
		}
		if item.KG <= 0 {
			return fmt.Errorf("batch weight must be positive")
		}
		seen[item.Ref] = true
	}
	return nil
}
func ProcessBatch(items []BatchItem, limit float64) BatchResult {
	out := BatchResult{Items: append([]BatchItem(nil), items...)}
	sort.Slice(out.Items, func(i, j int) bool { return out.Items[i].Ref < out.Items[j].Ref })
	remaining := limit
	for i := range out.Items {
		if remaining >= out.Items[i].KG {
			out.Items[i].Accepted = true
			remaining -= out.Items[i].KG
			out.AcceptedKG += out.Items[i].KG
		} else {
			out.Items[i].Reason = "daily capacity exhausted"
			out.RejectedKG += out.Items[i].KG
		}
	}
	return out
}
func BatchWindow(items []BatchItem, start, end time.Time) bool {
	if !end.After(start) {
		return false
	}
	return len(items) > 0
}
