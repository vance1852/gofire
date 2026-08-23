package audit

import "fmt"

type Outcome string

const (
	OutcomeSuccess  Outcome = "success"
	OutcomeFailure  Outcome = "failure"
	OutcomeRejected Outcome = "rejected"
)

func ValidateOutcome(value Outcome) error {
	if value != OutcomeSuccess && value != OutcomeFailure && value != OutcomeRejected {
		return fmt.Errorf("outcome invalid")
	}
	return nil
}
func IsSuccessful(value Outcome) bool { return value == OutcomeSuccess }
func IsTerminal(value Outcome) bool   { return value != OutcomeSuccess }
