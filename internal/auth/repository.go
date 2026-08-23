package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type Repository struct {
	DB *sql.DB
}

func (r Repository) FindAccountByUsername(ctx context.Context, username string) (AccountRecord, error) {
	if r.DB == nil {
		return AccountRecord{}, ErrInvalidConfig
	}
	var account AccountRecord
	err := r.DB.QueryRowContext(ctx, `
		SELECT id, plant_id, username, role, password_hash, active
		FROM users
		WHERE username = $1`, username).Scan(
		&account.UserID,
		&account.PlantID,
		&account.Username,
		&account.Role,
		&account.PasswordHash,
		&account.Active,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountRecord{}, ErrAccountNotFound
	}
	if err != nil {
		return AccountRecord{}, storeError("find account", err)
	}
	return account, nil
}

func (r Repository) CreateSession(ctx context.Context, token string, userID int64, expiresAt time.Time) error {
	if r.DB == nil {
		return ErrInvalidConfig
	}
	_, err := r.DB.ExecContext(ctx, `
		INSERT INTO sessions(id, user_id, expires_at)
		VALUES ($1, $2, $3)`, token, userID, expiresAt)
	if err != nil {
		return storeError("create session", err)
	}
	return nil
}

func (r Repository) FindSession(ctx context.Context, token string) (SessionRecord, error) {
	if r.DB == nil {
		return SessionRecord{}, ErrInvalidConfig
	}
	var session SessionRecord
	err := r.DB.QueryRowContext(ctx, `
		SELECT s.id::text, u.id, u.plant_id, u.username, u.role,
		       s.expires_at, s.revoked_at, u.active
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.id = $1`, token).Scan(
		&session.SessionID,
		&session.UserID,
		&session.PlantID,
		&session.Username,
		&session.Role,
		&session.ExpiresAt,
		&session.RevokedAt,
		&session.Active,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionRecord{}, ErrSessionNotFound
	}
	if err != nil {
		return SessionRecord{}, storeError("find session", err)
	}
	return session, nil
}

func (r Repository) RevokeSession(ctx context.Context, token string, userID int64, revokedAt time.Time) (bool, error) {
	if r.DB == nil {
		return false, ErrInvalidConfig
	}
	result, err := r.DB.ExecContext(ctx, `
		UPDATE sessions s
		SET revoked_at = $3
		FROM users u
		WHERE s.id = $1
		  AND s.user_id = $2
		  AND u.id = s.user_id
		  AND u.active
		  AND s.revoked_at IS NULL
		  AND s.expires_at > $3`, token, userID, revokedAt)
	if err != nil {
		return false, storeError("revoke session", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, storeError("read revoked session count", err)
	}
	if rows > 1 {
		return false, fmt.Errorf("%w: revoke session affected %d rows", ErrStoreUnavailable, rows)
	}
	return rows == 1, nil
}

func storeError(operation string, err error) error {
	return fmt.Errorf("%w: %s: %w", ErrStoreUnavailable, operation, err)
}
