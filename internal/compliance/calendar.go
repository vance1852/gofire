package compliance

import (
	"fmt"
	"time"
)

type Holiday struct {
	Date time.Time
	Name string
}

func IsBusinessDay(day time.Time, holidays []Holiday) bool {
	weekday := day.Weekday()
	if weekday == time.Saturday || weekday == time.Sunday {
		return false
	}
	for _, h := range holidays {
		if day.Year() == h.Date.Year() && day.YearDay() == h.Date.YearDay() {
			return false
		}
	}
	return true
}
func NextBusinessDay(day time.Time, holidays []Holiday) time.Time {
	for !IsBusinessDay(day, holidays) {
		day = day.Add(24 * time.Hour)
	}
	return day
}
func ValidateHoliday(h Holiday) error {
	if h.Date.IsZero() || h.Name == "" {
		return fmt.Errorf("holiday incomplete")
	}
	return nil
}
