ALTER TABLE worker_jobs ADD COLUMN IF NOT EXISTS lease_token UUID;

CREATE UNIQUE INDEX IF NOT EXISTS worker_jobs_lease_token_idx
  ON worker_jobs(lease_token)
  WHERE lease_token IS NOT NULL;

CREATE INDEX IF NOT EXISTS stabilization_runs_lot_attempt_idx
  ON stabilization_runs(ash_lot_id, attempt DESC, id DESC);
