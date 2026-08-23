package compliance

import (
	"context"
	"database/sql"
	"fmt"
)

type Report struct {
	PlantID  int64
	From, To string
	Exceeded int
}
type Service struct{ DB *sql.DB }

func (s Service) Summarize(ctx context.Context, plantID int64, from, to string) (Report, error) {
	var r Report
	r.PlantID = plantID
	r.From = from
	r.To = to
	err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM emission_samples e JOIN incineration_batches b ON b.id=e.batch_id WHERE b.plant_id=$1 AND e.sampled_at >= $2::timestamptz AND e.sampled_at < $3::timestamptz AND e.verdict='exceeded'`, plantID, from, to).Scan(&r.Exceeded)
	if err != nil {
		return r, fmt.Errorf("compliance report: %w", err)
	}
	return r, nil
}
