package audit

import "testing"

func TestDiffAndRedact(t *testing.T) {
	changes := Diff(map[string]any{"status": "open", "secret": "x"}, map[string]any{"status": "closed", "secret": "y"})
	if len(changes) != 2 || RequireChange(changes, "status") != nil {
		t.Fatal("diff mismatch")
	}
	redacted := Redact(map[string]any{"secret": "x"}, "secret")
	if redacted["secret"] != "[REDACTED]" {
		t.Fatal("redaction failed")
	}
}
