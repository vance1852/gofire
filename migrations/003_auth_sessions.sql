CREATE INDEX IF NOT EXISTS sessions_active_user_idx
  ON sessions(user_id, expires_at DESC)
  WHERE revoked_at IS NULL;
