package intake

import "fmt"

type Quota struct{ Daily, Used float64 }

func (q Quota) Validate() error {
	if q.Daily <= 0 || q.Used < 0 || q.Used > q.Daily {
		return fmt.Errorf("quota invalid")
	}
	return nil
}
func (q Quota) Remaining() float64 { return q.Daily - q.Used }
func (q Quota) Reserve(value float64) (Quota, error) {
	if value <= 0 || q.Remaining() < value {
		return q, fmt.Errorf("quota insufficient")
	}
	q.Used += value
	return q, nil
}
func (q Quota) Release(value float64) Quota {
	q.Used -= value
	if q.Used < 0 {
		q.Used = 0
	}
	return q
}
