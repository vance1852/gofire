package audit

import (
	"fmt"
	"time"
)

func RetentionDeadline(created time.Time, days int) time.Time {
	if days < 0 {
		days = 0
	}
	return created.Add(time.Duration(days) * 24 * time.Hour)
}
func EligibleForArchive(created, now time.Time, days int) bool {
	return !created.IsZero() && !now.Before(RetentionDeadline(created, days))
}
func ValidateRetention(days int) error {
	if days < 1 || days > 3650 {
		return fmt.Errorf("retention days outside policy")
	}
	return nil
}
func SortRecords(records []Record) []Record {
	out := append([]Record(nil), records...)
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].CreatedAt.Before(out[i].CreatedAt) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
