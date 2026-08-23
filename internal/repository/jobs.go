package repository

import (
	"context"
	"database/sql"
	"time"
)

type Job struct {
	ID, AggregateID int64
	Kind, Status    string
	Attempts        int
	LeaseUntil      *time.Time
}
type Jobs struct{ DB *sql.DB }

func (j Jobs) Enqueue(ctx context.Context, kind string, id int64, at time.Time) error {
	_, err := j.DB.ExecContext(ctx, `INSERT INTO worker_jobs(kind,aggregate_id,status,available_at) VALUES($1,$2,'queued',$3) ON CONFLICT(kind,aggregate_id) DO NOTHING`, kind, id, at)
	return err
}
func (j Jobs) Claim(ctx context.Context, now time.Time, lease time.Duration) (Job, error) {
	tx, err := j.DB.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	var out Job
	err = tx.QueryRowContext(ctx, `SELECT id,kind,aggregate_id,attempts FROM worker_jobs WHERE (status='queued' OR (status='leased' AND lease_until < $1)) AND available_at <= $1 ORDER BY available_at,id FOR UPDATE SKIP LOCKED LIMIT 1`, now).Scan(&out.ID, &out.Kind, &out.AggregateID, &out.Attempts)
	if err != nil {
		return out, err
	}
	until := now.Add(lease)
	_, err = tx.ExecContext(ctx, `UPDATE worker_jobs SET status='leased',attempts=attempts+1,lease_until=$1 WHERE id=$2`, until, out.ID)
	if err != nil {
		return out, err
	}
	out.Status = "leased"
	out.LeaseUntil = &until
	return out, tx.Commit()
}
func (j Jobs) Complete(ctx context.Context, id int64, errValue error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	status := "succeeded"
	message := any(nil)
	if errValue != nil {
		status = "retryable"
		message = errValue.Error()
	}
	_, err := j.DB.ExecContext(ctx, `UPDATE worker_jobs SET status=$1,last_error=$2,lease_until=NULL WHERE id=$3`, status, message, id)
	return err
}
