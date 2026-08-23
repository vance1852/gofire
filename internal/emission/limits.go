package emission

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Limit struct {
	Pollutant, Unit       string
	Value                 float64
	ValidFrom, ValidUntil time.Time
}
type Repository struct{ DB *sql.DB }

func (r Repository) ActiveLimit(ctx context.Context, plantID int64, pollutant string, at time.Time) (Limit, error) {
	var l Limit
	err := r.DB.QueryRowContext(ctx, `SELECT pollutant,unit,limit_value,valid_from,COALESCE(valid_until,'9999-12-31') FROM emission_limits WHERE plant_id=$1 AND pollutant=$2 AND valid_from <= $3 AND (valid_until IS NULL OR valid_until > $3) ORDER BY valid_from DESC LIMIT 1`, plantID, pollutant, at).Scan(&l.Pollutant, &l.Unit, &l.Value, &l.ValidFrom, &l.ValidUntil)
	if err == sql.ErrNoRows {
		return l, fmt.Errorf("%w: %s", ErrLimitNotConfigured, pollutant)
	}
	if err != nil {
		return l, fmt.Errorf("active emission limit: %w", err)
	}
	return l, nil
}

func (r Repository) BatchBelongsToPlant(ctx context.Context, plantID, batchID int64) (bool, error) {
	var exists bool
	err := r.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM incineration_batches WHERE id=$1 AND plant_id=$2)`, batchID, plantID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check emission batch: %w", err)
	}
	return exists, nil
}

func (r Repository) Record(ctx context.Context, batchID int64, s Sample, at time.Time) (int64, error) {
	if err := ValidateUnit(s.Pollutant, s.Unit); err != nil {
		return 0, err
	}
	v, err := Evaluate(s)
	if err != nil {
		return 0, err
	}
	var id int64
	err = r.DB.QueryRowContext(ctx, `INSERT INTO emission_samples(batch_id,pollutant,value,unit,sampled_at,verdict,evaluated_at) VALUES($1,$2,$3,$4,$5,$6,$5) RETURNING id`, batchID, s.Pollutant, s.Value, s.Unit, at, v).Scan(&id)
	return id, err
}
func RequiresAlert(v Verdict) bool { return v == Exceeded }
