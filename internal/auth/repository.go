package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

type Repository struct {
	DB *sql.DB
}

type loginAttemptState struct {
	windowStartedAt time.Time
	failures        int
	blockedUntil    sql.NullTime
}

func (r Repository) AuthenticateAccountAndCreateSession(ctx context.Context, command LoginCommand) (AccountRecord, error) {
	if r.DB == nil || command.Username == "" || command.Password == "" || command.Token == "" ||
		command.SessionTTL <= 0 || !command.Policy.valid() {
		return AccountRecord{}, ErrInvalidConfig
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return AccountRecord{}, storeError(ctx, "begin login", err)
	}
	defer func() { _ = tx.Rollback() }()

	key := loginAttemptKey(command.Username)
	attempt, now, err := lockLoginAttempt(ctx, tx, key)
	if err != nil {
		return AccountRecord{}, err
	}
	if attempt.blockedUntil.Valid && now.Before(attempt.blockedUntil.Time) {
		if err := tx.Commit(); err != nil {
			return AccountRecord{}, storeError(ctx, "commit blocked login", err)
		}
		return AccountRecord{}, RateLimitError{RetryAfter: attempt.blockedUntil.Time.Sub(now)}
	}
	if now.Before(attempt.windowStartedAt) || !now.Before(attempt.windowStartedAt.Add(command.Policy.Window)) {
		attempt.windowStartedAt = now
		attempt.failures = 0
		attempt.blockedUntil = sql.NullTime{}
	}

	var account AccountRecord
	err = tx.QueryRowContext(ctx, `
		SELECT id, plant_id, username, role, password_hash, active, auth_version
		FROM users
		WHERE username = $1
		FOR UPDATE`, command.Username).Scan(
		&account.UserID,
		&account.PlantID,
		&account.Username,
		&account.Role,
		&account.PasswordHash,
		&account.Active,
		&account.AuthVersion,
	)
	if errors.Is(err, sql.ErrNoRows) {
		consumeDummyPasswordHash(command.Password)
		return finishFailedLogin(ctx, tx, key, attempt, command, now)
	}
	if err != nil {
		return AccountRecord{}, storeError(ctx, "find login account", err)
	}

	valid, legacy := verifyStoredPassword(account.PasswordHash, command.Password)
	if !valid {
		return finishFailedLogin(ctx, tx, key, attempt, command, now)
	}
	if !account.Active {
		if legacy {
			consumeDummyPasswordHash(command.Password)
		}
		return finishFailedLogin(ctx, tx, key, attempt, command, now)
	}
	if legacy {
		upgradedHash, err := hashMigratedPassword(command.Password)
		if err != nil {
			return AccountRecord{}, fmt.Errorf("%w: upgrade password hash: %v", ErrInvalidConfig, err)
		}
		result, err := tx.ExecContext(ctx, `
			UPDATE users
			SET password_hash = $2
			WHERE id = $1 AND password_hash = $3`, account.UserID, upgradedHash, account.PasswordHash)
		if err != nil {
			return AccountRecord{}, storeError(ctx, "upgrade password hash", err)
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return AccountRecord{}, storeError(ctx, "read password upgrade count", err)
		}
		if rows != 1 {
			return AccountRecord{}, fmt.Errorf("%w: password upgrade affected %d rows", ErrStoreUnavailable, rows)
		}
		account.PasswordHash = upgradedHash
	}

	expiresAt := now.Add(command.SessionTTL)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO sessions(id, user_id, expires_at, auth_version)
		VALUES ($1, $2, $3, $4)`, command.Token, account.UserID, expiresAt, account.AuthVersion); err != nil {
		return AccountRecord{}, storeError(ctx, "create session", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM auth_login_attempts WHERE username_key = $1`, key); err != nil {
		return AccountRecord{}, storeError(ctx, "clear login attempts", err)
	}
	if err := tx.Commit(); err != nil {
		return AccountRecord{}, storeError(ctx, "commit login", err)
	}
	account.SessionExpiresAt = expiresAt
	return account, nil
}

func lockLoginAttempt(ctx context.Context, tx *sql.Tx, key string) (loginAttemptState, time.Time, error) {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO auth_login_attempts(username_key, window_started_at, failure_count, updated_at)
		VALUES ($1, clock_timestamp(), 0, clock_timestamp())
		ON CONFLICT (username_key) DO NOTHING`, key); err != nil {
		return loginAttemptState{}, time.Time{}, storeError(ctx, "initialize login attempts", err)
	}
	var state loginAttemptState
	if err := tx.QueryRowContext(ctx, `
		SELECT window_started_at, failure_count, blocked_until
		FROM auth_login_attempts
		WHERE username_key = $1
		FOR UPDATE`, key).Scan(&state.windowStartedAt, &state.failures, &state.blockedUntil); err != nil {
		return loginAttemptState{}, time.Time{}, storeError(ctx, "lock login attempts", err)
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return loginAttemptState{}, time.Time{}, err
	}
	return state, now, nil
}

func finishFailedLogin(ctx context.Context, tx *sql.Tx, key string, state loginAttemptState, command LoginCommand, now time.Time) (AccountRecord, error) {
	state.failures++
	var blockedUntil any
	var resultErr error = ErrInvalidCredentials
	if state.failures >= command.Policy.MaxFailures {
		until := now.Add(command.Policy.BlockFor)
		blockedUntil = until
		resultErr = RateLimitError{RetryAfter: command.Policy.BlockFor}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE auth_login_attempts
		SET window_started_at = $2,
		    failure_count = $3,
		    blocked_until = $4,
		    updated_at = $5
		WHERE username_key = $1`, key, state.windowStartedAt, state.failures, blockedUntil, now); err != nil {
		return AccountRecord{}, storeError(ctx, "record failed login", err)
	}
	if err := tx.Commit(); err != nil {
		return AccountRecord{}, storeError(ctx, "commit failed login", err)
	}
	return AccountRecord{}, resultErr
}

func loginAttemptKey(username string) string {
	digest := sha256.Sum256([]byte(username))
	return hex.EncodeToString(digest[:])
}

func (r Repository) FindSession(ctx context.Context, token string) (SessionRecord, error) {
	if r.DB == nil {
		return SessionRecord{}, ErrInvalidConfig
	}
	var session SessionRecord
	err := r.DB.QueryRowContext(ctx, `
		SELECT s.id::text, u.id, u.plant_id, u.username, u.role,
		       s.expires_at, s.revoked_at, u.active, s.auth_version, u.auth_version,
		       clock_timestamp()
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
		&session.SessionAuthVersion,
		&session.AccountAuthVersion,
		&session.ObservedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionRecord{}, ErrSessionNotFound
	}
	if err != nil {
		return SessionRecord{}, storeError(ctx, "find session", err)
	}
	return session, nil
}

func (r Repository) RevokeSession(ctx context.Context, token string, userID int64) (bool, error) {
	if r.DB == nil {
		return false, ErrInvalidConfig
	}
	result, err := r.DB.ExecContext(ctx, `
		UPDATE sessions
		SET revoked_at = clock_timestamp()
		WHERE id = $1
		  AND user_id = $2
		  AND revoked_at IS NULL`, token, userID)
	if err != nil {
		return false, storeError(ctx, "revoke session", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, storeError(ctx, "read revoked session count", err)
	}
	if rows > 1 {
		return false, fmt.Errorf("%w: revoke session affected %d rows", ErrStoreUnavailable, rows)
	}
	return rows == 1, nil
}

func (r Repository) SetAccountActive(ctx context.Context, userID int64, active bool) error {
	return r.rotateAccountSessions(ctx, userID, &active)
}

func (r Repository) RevokeAllSessions(ctx context.Context, userID int64) error {
	return r.rotateAccountSessions(ctx, userID, nil)
}

func (r Repository) rotateAccountSessions(ctx context.Context, userID int64, active *bool) error {
	if r.DB == nil || userID < 1 {
		return ErrInvalidConfig
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return storeError(ctx, "begin account session rotation", err)
	}
	defer func() { _ = tx.Rollback() }()
	var currentActive bool
	var currentVersion int64
	err = tx.QueryRowContext(ctx, `
		SELECT active, auth_version
		FROM users
		WHERE id = $1
		FOR UPDATE`, userID).Scan(&currentActive, &currentVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAccountNotFound
	}
	if err != nil {
		return storeError(ctx, "lock account authentication state", err)
	}
	if active != nil && currentActive == *active {
		if err := tx.Commit(); err != nil {
			return storeError(ctx, "commit unchanged account state", err)
		}
		return nil
	}
	var version int64
	if active == nil {
		err = tx.QueryRowContext(ctx, `
			UPDATE users
			SET auth_version = auth_version + 1
			WHERE id = $1
			RETURNING auth_version`, userID).Scan(&version)
	} else {
		err = tx.QueryRowContext(ctx, `
			UPDATE users
			SET active = $2, auth_version = auth_version + 1
			WHERE id = $1
			RETURNING auth_version`, userID, *active).Scan(&version)
	}
	if err != nil {
		return storeError(ctx, "rotate account authentication version", err)
	}
	if version != currentVersion+1 {
		return fmt.Errorf("%w: invalid rotated authentication version %d", ErrStoreUnavailable, version)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE sessions
		SET revoked_at = clock_timestamp()
		WHERE user_id = $1
		  AND revoked_at IS NULL`, userID); err != nil {
		return storeError(ctx, "revoke account sessions", err)
	}
	if err := tx.Commit(); err != nil {
		return storeError(ctx, "commit account session rotation", err)
	}
	return nil
}

func (r Repository) CleanupAuthenticationState(ctx context.Context, retention time.Duration, limit int) (CleanupResult, error) {
	if r.DB == nil || retention <= 0 || limit < 1 || limit > 10000 {
		return CleanupResult{}, ErrInvalidConfig
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return CleanupResult{}, storeError(ctx, "begin authentication cleanup", err)
	}
	defer func() { _ = tx.Rollback() }()
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return CleanupResult{}, err
	}
	before := now.Add(-retention)
	sessionResult, err := tx.ExecContext(ctx, `
		WITH removable AS (
			SELECT id
			FROM sessions
			WHERE expires_at <= $1 OR (revoked_at IS NOT NULL AND revoked_at <= $1)
			ORDER BY expires_at, id
			FOR UPDATE SKIP LOCKED
			LIMIT $2
		)
		DELETE FROM sessions s
		USING removable r
		WHERE s.id = r.id`, before, limit)
	if err != nil {
		return CleanupResult{}, storeError(ctx, "cleanup sessions", err)
	}
	sessions, err := sessionResult.RowsAffected()
	if err != nil {
		return CleanupResult{}, storeError(ctx, "read cleaned session count", err)
	}
	attemptResult, err := tx.ExecContext(ctx, `
		WITH removable AS (
			SELECT username_key
			FROM auth_login_attempts
			WHERE updated_at <= $1 AND (blocked_until IS NULL OR blocked_until <= $1)
			ORDER BY updated_at, username_key
			FOR UPDATE SKIP LOCKED
			LIMIT $2
		)
		DELETE FROM auth_login_attempts a
		USING removable r
		WHERE a.username_key = r.username_key`, before, limit)
	if err != nil {
		return CleanupResult{}, storeError(ctx, "cleanup login attempts", err)
	}
	attempts, err := attemptResult.RowsAffected()
	if err != nil {
		return CleanupResult{}, storeError(ctx, "read cleaned login attempt count", err)
	}
	if err := tx.Commit(); err != nil {
		return CleanupResult{}, storeError(ctx, "commit authentication cleanup", err)
	}
	return CleanupResult{Sessions: sessions, LoginAttempts: attempts}, nil
}

func databaseNow(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return time.Time{}, storeError(ctx, "read database clock", err)
	}
	return now.UTC(), nil
}

func storeError(ctx context.Context, operation string, err error) error {
	if ctx != nil {
		if contextErr := ctx.Err(); contextErr != nil {
			return fmt.Errorf("%s: %w", operation, contextErr)
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return fmt.Errorf("%w: %s: %w", ErrStoreUnavailable, operation, err)
}
