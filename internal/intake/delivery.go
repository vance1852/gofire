package intake

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Status string

const (
	Scheduled Status = "scheduled"
	Arrived   Status = "arrived"
	Accepted  Status = "accepted"
	Rejected  Status = "rejected"
	Cancelled Status = "cancelled"
)

type Delivery struct {
	ID, ContractID, Version int64
	ExternalRef             string
	Status                  Status
	DeclaredKG              float64
}
type Service struct{ DB *sql.DB }

func (s Service) Arrive(ctx context.Context, id, version int64, at time.Time) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE waste_deliveries SET status='arrived',arrived_at=$1,version=version+1 WHERE id=$2 AND version=$3 AND status='scheduled'`, at, id, version)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("delivery cannot arrive")
	}
	return nil
}
func (s Service) Accept(ctx context.Context, id, version int64, netKG float64, operatorID int64, at time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM waste_deliveries WHERE id=$1 FOR UPDATE`, id).Scan(&status); err != nil {
		return err
	}
	if status != "arrived" {
		return fmt.Errorf("delivery not arrived")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO weighings(delivery_id,gross_kg,tare_kg,operator_id,measured_at) VALUES($1,$2,0,$3,$4)`, id, netKG, operatorID, at); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE waste_deliveries SET status='accepted',accepted_at=$1,version=version+1 WHERE id=$2 AND version=$3`, at, id, version); err != nil {
		return err
	}
	return tx.Commit()
}
