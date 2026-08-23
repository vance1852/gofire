package worker

import "fmt"

type WorkerPolicy struct {
	MaxAttempts, MaxConcurrent int
	LeaseSeconds               int
}

func (p WorkerPolicy) Validate() error {
	if p.MaxAttempts < 1 || p.MaxConcurrent < 1 || p.LeaseSeconds < 1 {
		return fmt.Errorf("worker policy invalid")
	}
	return nil
}
func (p WorkerPolicy) CanStart(active int) bool {
	return p.Validate() == nil && active < p.MaxConcurrent
}
func (p WorkerPolicy) Lease() int { return p.LeaseSeconds }
