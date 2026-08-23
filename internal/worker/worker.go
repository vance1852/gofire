package worker

import (
	"context"
	"database/sql"
	"errors"
	"github.com/vance1852/gofire/internal/repository"
	"log/slog"
	"time"
)

type Handler func(context.Context, repository.Job) error
type Worker struct {
	Jobs            repository.Jobs
	Interval, Lease time.Duration
	Handler         Handler
	Logger          *slog.Logger
}

func (w Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(w.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case now := <-ticker.C:
			job, err := w.Jobs.Claim(ctx, now, w.Lease)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				return err
			}
			if err = w.Handler(ctx, job); err != nil {
				w.Logger.Error("worker job failed", "job_id", job.ID, "error", err)
				_ = w.Jobs.Complete(context.Background(), job.ID, err)
			} else {
				_ = w.Jobs.Complete(context.Background(), job.ID, nil)
			}
		}
	}
}
