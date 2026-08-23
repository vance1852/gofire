package maintenance

import "fmt"

type Status string

const (
	Open       Status = "open"
	Assigned   Status = "assigned"
	InProgress Status = "in_progress"
	Blocked    Status = "blocked"
	Completed  Status = "completed"
	Cancelled  Status = "cancelled"
)

type WorkOrder struct {
	ID      int64
	Status  Status
	Version int64
}

func Transition(w WorkOrder, next Status) (WorkOrder, error) {
	valid := map[Status]map[Status]bool{Open: {Assigned: true, Cancelled: true}, Assigned: {InProgress: true, Blocked: true, Cancelled: true}, InProgress: {Blocked: true, Completed: true, Cancelled: true}, Blocked: {InProgress: true, Cancelled: true}, Completed: {}, Cancelled: {}}
	if !valid[w.Status][next] {
		return w, fmt.Errorf("invalid maintenance transition")
	}
	w.Status = next
	w.Version++
	return w, nil
}
