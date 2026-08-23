package intake

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type ValidationIssue struct{ Field, Message string }

func ValidateDeliveryInput(in DeliveryInput) []ValidationIssue {
	issues := make([]ValidationIssue, 0)
	if strings.TrimSpace(in.ExternalRef) == "" {
		issues = append(issues, ValidationIssue{"external_ref", "external reference is required"})
	}
	if in.DeclaredKG <= 0 || math.IsNaN(in.DeclaredKG) {
		issues = append(issues, ValidationIssue{"declared_kg", "declared weight must be positive"})
	}
	if in.ArrivalWindowStart.IsZero() {
		issues = append(issues, ValidationIssue{"arrival_start", "arrival start is required"})
	}
	if in.ArrivalWindowEnd.IsZero() {
		issues = append(issues, ValidationIssue{"arrival_end", "arrival end is required"})
	}
	if !in.ArrivalWindowEnd.After(in.ArrivalWindowStart) {
		issues = append(issues, ValidationIssue{"arrival_window", "arrival end must follow start"})
	}
	return issues
}
func NormalizeSupplier(value string) string { return strings.ToUpper(strings.TrimSpace(value)) }
func NormalizePermit(value string) string   { return strings.ToUpper(strings.TrimSpace(value)) }
func EnsureNoIssues(issues []ValidationIssue) error {
	if len(issues) == 0 {
		return nil
	}
	return fmt.Errorf("%s: %s", issues[0].Field, issues[0].Message)
}
func WindowContains(start, end, at time.Time) bool    { return !at.Before(start) && at.Before(end) }
func WindowLength(start, end time.Time) time.Duration { return end.Sub(start) }
func DeliveryAge(created, now time.Time) time.Duration {
	if now.Before(created) {
		return 0
	}
	return now.Sub(created)
}
