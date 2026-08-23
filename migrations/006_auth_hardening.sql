ALTER TABLE users
  ADD COLUMN IF NOT EXISTS auth_version BIGINT NOT NULL DEFAULT 1;

ALTER TABLE sessions
  ADD COLUMN IF NOT EXISTS auth_version BIGINT;

UPDATE sessions s
SET auth_version = u.auth_version
FROM users u
WHERE u.id = s.user_id
  AND s.auth_version IS NULL;

ALTER TABLE sessions
  ALTER COLUMN auth_version SET NOT NULL;

ALTER TABLE sessions
  ALTER COLUMN auth_version DROP DEFAULT;

CREATE TABLE IF NOT EXISTS auth_login_attempts (
  username_key TEXT PRIMARY KEY CHECK (length(username_key) = 64),
  window_started_at TIMESTAMPTZ NOT NULL,
  failure_count INTEGER NOT NULL DEFAULT 0 CHECK (failure_count >= 0),
  blocked_until TIMESTAMPTZ,
  updated_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS sessions_cleanup_idx
  ON sessions(expires_at, revoked_at);

CREATE INDEX IF NOT EXISTS auth_login_attempts_cleanup_idx
  ON auth_login_attempts(updated_at, blocked_until);
