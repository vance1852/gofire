package repository

import (
	"context"
	"database/sql"
	"fmt"
)

type AdvisoryLocker struct{ DB *sql.DB }

func (l AdvisoryLocker) Acquire(ctx context.Context, key int64) error {
	var ok bool
	if err := l.DB.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("advisory lock unavailable")
	}
	return nil
}
func (l AdvisoryLocker) Release(ctx context.Context, key int64) error {
	var ok bool
	if err := l.DB.QueryRowContext(ctx, `SELECT pg_advisory_unlock($1)`, key).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("advisory lock not held")
	}
	return nil
}
