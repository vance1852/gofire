package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

func Digest(event Event) string {
	value := event.RequestID + "|" + event.ObjectType + "|" + event.ObjectID + "|" + event.Action + "|" + event.Result
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
func VerifyDigest(event Event, digest string) error {
	if Digest(event) != digest {
		return fmt.Errorf("audit digest mismatch")
	}
	return nil
}
func ChainDigest(previous string, event Event) string {
	return Digest(Event{RequestID: previous, ObjectType: event.ObjectType, ObjectID: event.ObjectID, Action: event.Action, Result: event.Result})
}
