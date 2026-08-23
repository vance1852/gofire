package audit

import (
	"fmt"
	"reflect"
)

type Change struct {
	Field         string
	Before, After any
}

func Diff(before, after map[string]any) []Change {
	keys := map[string]bool{}
	for k := range before {
		keys[k] = true
	}
	for k := range after {
		keys[k] = true
	}
	out := make([]Change, 0)
	for k := range keys {
		if !reflect.DeepEqual(before[k], after[k]) {
			out = append(out, Change{Field: k, Before: before[k], After: after[k]})
		}
	}
	return out
}
func RequireChange(changes []Change, field string) error {
	for _, c := range changes {
		if c.Field == field {
			return nil
		}
	}
	return fmt.Errorf("field %s did not change", field)
}
func Redact(details map[string]any, fields ...string) map[string]any {
	out := map[string]any{}
	for k, v := range details {
		out[k] = v
	}
	for _, f := range fields {
		if _, ok := out[f]; ok {
			out[f] = "[REDACTED]"
		}
	}
	return out
}
