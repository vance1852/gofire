package emission

import "fmt"

type DataQuality struct{ Missing, OutOfRange, Duplicate int }

func (q DataQuality) Validate() error {
	if q.Missing < 0 || q.OutOfRange < 0 || q.Duplicate < 0 {
		return fmt.Errorf("quality counters invalid")
	}
	return nil
}
func (q DataQuality) Usable(total int) bool {
	return total > 0 && q.Missing+q.OutOfRange+q.Duplicate < total
}
func (q DataQuality) Score(total int) float64 {
	if total <= 0 {
		return 0
	}
	valid := total - q.Missing - q.OutOfRange - q.Duplicate
	if valid < 0 {
		valid = 0
	}
	return float64(valid) / float64(total)
}
