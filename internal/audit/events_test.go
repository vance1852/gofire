package audit

import "testing"

func TestOutcomes(t *testing.T) {
	if ValidateOutcome(OutcomeSuccess) != nil || !IsSuccessful(OutcomeSuccess) || !IsTerminal(OutcomeFailure) {
		t.Fatal("outcome failed")
	}
	if ValidateOutcome("bad") == nil {
		t.Fatal("bad outcome accepted")
	}
}
