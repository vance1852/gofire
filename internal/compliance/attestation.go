package compliance

import "fmt"

type Attestation struct {
	Signer, Statement string
	Signed            bool
}

func (a Attestation) Validate() error {
	if a.Signer == "" || a.Statement == "" {
		return fmt.Errorf("attestation incomplete")
	}
	return nil
}
func (a Attestation) Ready() bool { return a.Signed && a.Validate() == nil }
