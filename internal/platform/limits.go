package platform

import "fmt"

type Limits struct {
	MaxBodyBytes int64
	MaxPageSize  int
	MaxBatchSize int
}

func (l Limits) Validate() error {
	if l.MaxBodyBytes <= 0 || l.MaxPageSize <= 0 || l.MaxBatchSize <= 0 {
		return fmt.Errorf("limits must be positive")
	}
	return nil
}
func (l Limits) ClampPage(value int) int {
	if value < 1 {
		return 1
	}
	if value > l.MaxPageSize {
		return l.MaxPageSize
	}
	return value
}
func (l Limits) AcceptBatch(size int) bool { return size > 0 && size <= l.MaxBatchSize }
