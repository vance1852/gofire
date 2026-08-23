package compliance

import (
	"testing"
	"time"
)

func TestCalendar(t *testing.T) {
	sat := time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC)
	if IsBusinessDay(sat, nil) {
		t.Fatal("saturday is business day")
	}
	monday := NextBusinessDay(sat, nil)
	if monday.Weekday() != time.Monday {
		t.Fatalf("%v", monday)
	}
}
func TestHolidayValidation(t *testing.T) {
	if ValidateHoliday(Holiday{Name: "x"}) == nil {
		t.Fatal("missing date accepted")
	}
}
