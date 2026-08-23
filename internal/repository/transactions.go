package repository

import (
	"context"
	"database/sql"
)

type TxRunner struct{ DB *sql.DB }

func (r TxRunner) Run(ctx context.Context, fn func(context.Context, *sql.Tx) error) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err = fn(ctx, tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}
func RollbackOnCancel(ctx context.Context, tx *sql.Tx) error {
	if err := ctx.Err(); err != nil {
		_ = tx.Rollback()
		return err
	}
	return nil
}
func RowsAffected(result sql.Result) (int64, error) { return result.RowsAffected() }
