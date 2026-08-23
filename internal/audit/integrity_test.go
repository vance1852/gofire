package audit

import "testing"

func TestIntegrity(t *testing.T) {
	e := Event{RequestID: "r", ObjectType: "x", ObjectID: "1", Action: "a", Result: "success"}
	d := Digest(e)
	if VerifyDigest(e, d) != nil || ChainDigest("prev", e) == "" {
		t.Fatal("digest invalid")
	}
}
