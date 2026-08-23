package emission

import "fmt"

type Verdict string

const (
	Pending     Verdict = "pending"
	WithinLimit Verdict = "within_limit"
	Exceeded    Verdict = "exceeded"
)

type Sample struct {
	Pollutant, Unit string
	Value, Limit    float64
}

func Evaluate(s Sample) (Verdict, error) {
	if s.Pollutant == "" || s.Unit == "" {
		return Pending, fmt.Errorf("sample identity is required")
	}
	if s.Value > s.Limit {
		return Exceeded, nil
	}
	return WithinLimit, nil
}
