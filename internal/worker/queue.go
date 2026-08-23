package worker

import "fmt"

type QueueStats struct{ Queued, Leased, Succeeded, Failed int }

func (q QueueStats) Validate() error {
	if q.Queued < 0 || q.Leased < 0 || q.Succeeded < 0 || q.Failed < 0 {
		return fmt.Errorf("queue stats invalid")
	}
	return nil
}
func (q QueueStats) Pending() int { return q.Queued + q.Leased }
func (q QueueStats) Healthy() bool {
	return q.Failed == 0 || q.Failed < q.Succeeded+q.Queued+q.Leased+1
}
