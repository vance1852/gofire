package dispatch

import (
	"context"
	"database/sql"
	"fmt"
)

// AppendCheckpoint persists one ordered tracking checkpoint and advances the
// manifest version in the same transaction. The row lock serializes competing
// updates for a manifest while the version check protects stale callers.
func (r Repository) AppendCheckpoint(ctx context.Context, manifestID, version int64, next Checkpoint) error {
	if err := next.Valid(); err != nil {
		return err
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status Status
	var currentVersion int64
	if err = tx.QueryRowContext(ctx, `SELECT status,version FROM manifests WHERE id=$1 FOR UPDATE`, manifestID).Scan(&status, &currentVersion); err != nil {
		return err
	}
	if currentVersion != version {
		return fmt.Errorf("manifest version conflict")
	}
	if status == Voided || status == Delivered {
		return fmt.Errorf("manifest cannot accept tracking checkpoint")
	}
	var last Checkpoint
	var sequence int64
	err = tx.QueryRowContext(ctx, `SELECT sequence,location,arrived_at,signed_by FROM manifest_checkpoints WHERE manifest_id=$1 ORDER BY sequence DESC LIMIT 1`, manifestID).Scan(&sequence, &last.Location, &last.ArrivedAt, &last.SignedBy)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == nil {
		if _, err = AppendCheckpoint([]Checkpoint{last}, next); err != nil {
			return err
		}
	}
	sequence++
	if _, err = tx.ExecContext(ctx, `INSERT INTO manifest_checkpoints(manifest_id,sequence,location,arrived_at,signed_by) VALUES($1,$2,$3,$4,$5)`, manifestID, sequence, next.Location, next.ArrivedAt, next.SignedBy); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manifests SET version=version+1 WHERE id=$1 AND version=$2`, manifestID, version); err != nil {
		return err
	}
	return tx.Commit()
}

func (r Repository) Checkpoints(ctx context.Context, manifestID int64) ([]Checkpoint, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT location,arrived_at,signed_by FROM manifest_checkpoints WHERE manifest_id=$1 ORDER BY sequence`, manifestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Checkpoint
	for rows.Next() {
		var c Checkpoint
		if err := rows.Scan(&c.Location, &c.ArrivedAt, &c.SignedBy); err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}
