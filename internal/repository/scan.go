package repository

import (
	"database/sql"
	"fmt"
)

func ScanInt64(row interface{ Scan(...any) error }, destination *int64) error {
	if err := row.Scan(destination); err != nil {
		return fmt.Errorf("scan int64: %w", err)
	}
	return nil
}
func CloseRows(rows *sql.Rows) error {
	if rows == nil {
		return nil
	}
	return rows.Close()
}
func CheckRows(rows *sql.Rows) error {
	if rows == nil {
		return fmt.Errorf("rows is nil")
	}
	return rows.Err()
}
