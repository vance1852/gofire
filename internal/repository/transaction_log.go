package repository

import (
	"fmt"
	"time"
)

type TransactionLog struct {
	ID                int64
	Operation         string
	Started, Finished time.Time
	Committed         bool
	Error             string
}

func (l TransactionLog) Validate() error {
	if l.ID <= 0 || l.Operation == "" || l.Started.IsZero() {
		return fmt.Errorf("transaction log invalid")
	}
	if l.Committed && l.Finished.IsZero() {
		return fmt.Errorf("committed transaction needs finish")
	}
	return nil
}
func (l TransactionLog) Duration() time.Duration {
	if l.Finished.IsZero() {
		return 0
	}
	return l.Finished.Sub(l.Started)
}
func (l TransactionLog) Failed() bool { return !l.Committed && l.Error != "" }
