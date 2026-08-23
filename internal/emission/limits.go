package emission

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/vance1852/gofire/internal/audit"
)

type Limit struct {
	ID                    int64
	PlantID               int64
	Pollutant, Unit       string
	Value                 float64
	ValidFrom, ValidUntil time.Time
}

type Repository struct{ DB *sql.DB }

// RecordEvaluatedSample owns the complete monitoring transaction. Actor and
// batch ownership are revalidated in PostgreSQL before the authoritative
// clock and applicable limit are read.
func (r Repository) RecordEvaluatedSample(ctx context.Context, command RecordCommand) (RecordResult, error) {
	if r.DB == nil {
		return RecordResult{}, ErrStoreUnavailable
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return RecordResult{}, emissionStoreError(ctx, "begin sample transaction", err)
	}
	defer func() { _ = tx.Rollback() }()

	var storedRole string
	var active bool
	err = tx.QueryRowContext(ctx, `
		SELECT /* gofire_emission_actor_lock */ role, active
		FROM users
		WHERE id = $1 AND plant_id = $2
		FOR SHARE`, command.Actor.UserID, command.Actor.PlantID).Scan(&storedRole, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return RecordResult{}, ErrForbidden
	}
	if err != nil {
		return RecordResult{}, emissionStoreError(ctx, "lock emission actor", err)
	}
	if !active || storedRole != command.Actor.Role || (storedRole != "compliance" && storedRole != "admin") {
		return RecordResult{}, ErrForbidden
	}

	var batchStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT status
		FROM incineration_batches
		WHERE id = $1 AND plant_id = $2
		FOR SHARE`, command.BatchID, command.Actor.PlantID).Scan(&batchStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return RecordResult{}, ErrBatchNotFound
	}
	if err != nil {
		return RecordResult{}, emissionStoreError(ctx, "lock emission batch", err)
	}

	requestHash := sampleRequestHash(command)
	if existing, existingHash, err := loadRecordedSample(ctx, tx, command.BatchID, command.RequestKey); err == nil {
		if existingHash != requestHash {
			return RecordResult{}, ErrRequestConflict
		}
		existing.Replayed = true
		if err := tx.Commit(); err != nil {
			return RecordResult{}, emissionStoreError(ctx, "commit replayed sample", err)
		}
		return existing, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return RecordResult{}, emissionStoreError(ctx, "find replayed sample", err)
	}
	if !acceptsSamples(batchStatus) {
		return RecordResult{}, ErrBatchNotActive
	}

	at, err := emissionDatabaseNow(ctx, tx)
	if err != nil {
		return RecordResult{}, err
	}
	limit, err := lockActiveLimit(ctx, tx, command.Actor.PlantID, command.Pollutant, at)
	if err != nil {
		return RecordResult{}, err
	}
	if limit.Unit != command.Unit {
		return RecordResult{}, fmt.Errorf("%w: expected %s for %s", ErrInvalidUnit, limit.Unit, command.Pollutant)
	}
	verdict, err := Evaluate(Sample{
		Pollutant: command.Pollutant,
		Unit:      command.Unit,
		Value:     command.Value,
		Limit:     limit.Value,
	})
	if err != nil {
		return RecordResult{}, err
	}

	var sampleID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO emission_samples(
			batch_id, plant_id, limit_id, pollutant, value, limit_value, unit,
			sampled_at, verdict, evaluated_at, request_key, request_hash, recorded_by
		)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$8,$10,$11,$12)
		ON CONFLICT (batch_id, request_key) DO NOTHING
		RETURNING id`,
		command.BatchID,
		command.Actor.PlantID,
		limit.ID,
		command.Pollutant,
		command.Value,
		limit.Value,
		command.Unit,
		at,
		verdict,
		command.RequestKey,
		requestHash,
		command.Actor.UserID,
	).Scan(&sampleID)
	if errors.Is(err, sql.ErrNoRows) {
		existing, existingHash, loadErr := loadRecordedSample(ctx, tx, command.BatchID, command.RequestKey)
		if loadErr != nil {
			return RecordResult{}, emissionStoreError(ctx, "load concurrent sample", loadErr)
		}
		if existingHash != requestHash {
			return RecordResult{}, ErrRequestConflict
		}
		existing.Replayed = true
		if err := tx.Commit(); err != nil {
			return RecordResult{}, emissionStoreError(ctx, "commit concurrent sample replay", err)
		}
		return existing, nil
	}
	if err != nil {
		return RecordResult{}, emissionStoreError(ctx, "insert emission sample", err)
	}

	var alertID int64
	if verdict == Exceeded {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO emission_alerts(
				sample_id, plant_id, batch_id, pollutant, observed_value,
				limit_value, status, version, opened_at
			)
			VALUES($1,$2,$3,$4,$5,$6,'open',1,$7)
			RETURNING id`, sampleID, command.Actor.PlantID, command.BatchID, command.Pollutant, command.Value, limit.Value, at).Scan(&alertID)
		if err != nil {
			return RecordResult{}, emissionStoreError(ctx, "open emission alert", err)
		}
	}
	actorID := command.Actor.UserID
	err = (audit.Service{Repository: audit.Repository{DB: r.DB}}).SuccessTx(
		ctx,
		tx,
		command.RequestID,
		"emission_sample",
		strconv.FormatInt(sampleID, 10),
		"record",
		&actorID,
		map[string]any{
			"plant_id": command.Actor.PlantID,
			"batch_id": command.BatchID,
			"limit_id": limit.ID,
			"verdict":  verdict,
			"alert_id": alertID,
		},
	)
	if err != nil {
		return RecordResult{}, emissionStoreError(ctx, "audit emission sample", err)
	}
	if err := tx.Commit(); err != nil {
		return RecordResult{}, emissionStoreError(ctx, "commit emission sample", err)
	}
	return RecordResult{
		ID:         sampleID,
		LimitID:    limit.ID,
		AlertID:    alertID,
		Verdict:    verdict,
		LimitValue: limit.Value,
		SampledAt:  at,
	}, nil
}

func loadRecordedSample(ctx context.Context, tx *sql.Tx, batchID int64, requestKey string) (RecordResult, string, error) {
	var result RecordResult
	var requestHash string
	err := tx.QueryRowContext(ctx, `
		SELECT s.id, s.limit_id, COALESCE(a.id, 0), s.verdict,
		       s.limit_value, s.sampled_at, s.request_hash
		FROM emission_samples s
		LEFT JOIN emission_alerts a ON a.sample_id = s.id
		WHERE s.batch_id = $1 AND s.request_key = $2
		FOR SHARE OF s`, batchID, requestKey).Scan(
		&result.ID,
		&result.LimitID,
		&result.AlertID,
		&result.Verdict,
		&result.LimitValue,
		&result.SampledAt,
		&requestHash,
	)
	return result, requestHash, err
}

func lockActiveLimit(ctx context.Context, tx *sql.Tx, plantID int64, pollutant string, at time.Time) (Limit, error) {
	var limit Limit
	err := tx.QueryRowContext(ctx, `
		SELECT id, plant_id, pollutant, unit, limit_value, valid_from,
		       COALESCE(valid_until, '9999-12-31T23:59:59Z'::timestamptz)
		FROM emission_limits
		WHERE plant_id = $1
		  AND pollutant = $2
		  AND valid_from <= $3
		  AND (valid_until IS NULL OR valid_until > $3)
		ORDER BY valid_from DESC
		LIMIT 1
		FOR SHARE`, plantID, pollutant, at).Scan(
		&limit.ID,
		&limit.PlantID,
		&limit.Pollutant,
		&limit.Unit,
		&limit.Value,
		&limit.ValidFrom,
		&limit.ValidUntil,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Limit{}, fmt.Errorf("%w: %s", ErrLimitNotConfigured, pollutant)
	}
	if err != nil {
		return Limit{}, emissionStoreError(ctx, "lock active emission limit", err)
	}
	return limit, nil
}

func emissionDatabaseNow(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return time.Time{}, emissionStoreError(ctx, "read emission database clock", err)
	}
	return now.UTC(), nil
}

func sampleRequestHash(command RecordCommand) string {
	digest := sha256.New()
	_, _ = fmt.Fprintf(
		digest,
		"%d\x00%d\x00%d\x00%s\x00%s\x00%016x",
		command.Actor.UserID,
		command.Actor.PlantID,
		command.BatchID,
		command.Pollutant,
		command.Unit,
		math.Float64bits(command.Value),
	)
	return hex.EncodeToString(digest.Sum(nil))
}

func acceptsSamples(status string) bool {
	return status == "feeding" || status == "burning" || status == "cooling"
}

func emissionStoreError(ctx context.Context, operation string, err error) error {
	if ctx != nil {
		if contextErr := ctx.Err(); contextErr != nil {
			return fmt.Errorf("%s: %w", operation, contextErr)
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return fmt.Errorf("%w: %s: %v", ErrStoreUnavailable, operation, err)
}

func RequiresAlert(v Verdict) bool { return v == Exceeded }
