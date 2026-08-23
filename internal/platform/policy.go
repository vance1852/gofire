package platform

import "fmt"

type RuntimePolicy struct{ ShutdownSeconds, RequestTimeoutSeconds int }

func (p RuntimePolicy) Validate() error {
	if p.ShutdownSeconds < 1 || p.RequestTimeoutSeconds < 1 {
		return fmt.Errorf("runtime policy invalid")
	}
	return nil
}
func (p RuntimePolicy) ShutdownMillis() int { return p.ShutdownSeconds * 1000 }
func (p RuntimePolicy) RequestMillis() int  { return p.RequestTimeoutSeconds * 1000 }
