package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

type Idempotency struct{ DB *sql.DB }

func RequestHash(payload []byte) string { h := sha256.Sum256(payload); return hex.EncodeToString(h[:]) }
func (r Idempotency) Begin(ctx context.Context, key, hash string, expires time.Time) (bool, []byte, error) {
	if key == "" || hash == "" {
		return false, nil, fmt.Errorf("idempotency key and hash required")
	}
	var oldHash string
	var response []byte
	err := r.DB.QueryRowContext(ctx, `SELECT request_hash,response FROM idempotency_keys WHERE key=$1 AND expires_at>now()`, key).Scan(&oldHash, &response)
	if err == nil {
		if oldHash != hash {
			return false, nil, fmt.Errorf("idempotency key conflict")
		}
		return true, response, nil
	}
	if err != sql.ErrNoRows {
		return false, nil, err
	}
	_, err = r.DB.ExecContext(ctx, `INSERT INTO idempotency_keys(key,request_hash,expires_at) VALUES($1,$2,$3)`, key, hash, expires)
	return false, nil, err
}
func (r Idempotency) Finish(ctx context.Context, key string, response any) error {
	data, err := json.Marshal(response)
	if err != nil {
		return err
	}
	_, err = r.DB.ExecContext(ctx, `UPDATE idempotency_keys SET response=$1 WHERE key=$2`, data, key)
	return err
}
