CREATE TABLE IF NOT EXISTS burn_alarms (
  id BIGSERIAL PRIMARY KEY,
  batch_id BIGINT NOT NULL REFERENCES incineration_batches(id) ON DELETE CASCADE,
  code TEXT NOT NULL,
  level TEXT NOT NULL CHECK (level IN ('info','warning','critical')),
  message TEXT NOT NULL,
  raised_at TIMESTAMPTZ NOT NULL,
  raised_by BIGINT NOT NULL REFERENCES users(id),
  cleared_at TIMESTAMPTZ,
  cleared_by BIGINT REFERENCES users(id),
  version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
  CHECK (cleared_at IS NULL OR cleared_at >= raised_at),
  CHECK ((cleared_at IS NULL AND cleared_by IS NULL) OR (cleared_at IS NOT NULL AND cleared_by IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS burn_alarms_active_code_idx
  ON burn_alarms(batch_id, code) WHERE cleared_at IS NULL;
CREATE INDEX IF NOT EXISTS burn_alarms_active_critical_idx
  ON burn_alarms(batch_id, raised_at, id) WHERE level = 'critical' AND cleared_at IS NULL;

CREATE TABLE IF NOT EXISTS burn_recovery_jobs (
  id BIGSERIAL PRIMARY KEY,
  batch_id BIGINT NOT NULL REFERENCES incineration_batches(id) ON DELETE CASCADE,
  status TEXT NOT NULL CHECK (status IN ('pending','in_progress','completed')),
  reason TEXT NOT NULL CHECK (btrim(reason) <> ''),
  requested_by BIGINT NOT NULL REFERENCES users(id),
  assigned_to BIGINT REFERENCES users(id),
  lease_token TEXT,
  lease_until TIMESTAMPTZ,
  version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
  created_at TIMESTAMPTZ NOT NULL,
  completed_at TIMESTAMPTZ,
  UNIQUE (id, batch_id),
  CHECK (
    (status = 'pending' AND assigned_to IS NULL AND lease_token IS NULL AND lease_until IS NULL AND completed_at IS NULL)
    OR (status = 'in_progress' AND assigned_to IS NOT NULL AND lease_token IS NOT NULL AND lease_until IS NOT NULL AND completed_at IS NULL)
    OR (status = 'completed' AND assigned_to IS NULL AND lease_token IS NULL AND lease_until IS NULL AND completed_at IS NOT NULL)
  )
);
CREATE UNIQUE INDEX IF NOT EXISTS burn_recovery_jobs_active_idx
  ON burn_recovery_jobs(batch_id) WHERE status IN ('pending','in_progress');
CREATE INDEX IF NOT EXISTS burn_recovery_jobs_claim_idx
  ON burn_recovery_jobs(status, created_at, id);

CREATE TABLE IF NOT EXISTS burn_recovery_events (
  id BIGSERIAL PRIMARY KEY,
  recovery_job_id BIGINT NOT NULL,
  batch_id BIGINT NOT NULL REFERENCES incineration_batches(id) ON DELETE CASCADE,
  event_type TEXT NOT NULL CHECK (event_type IN ('requested','claimed','completed')),
  from_status TEXT NOT NULL CHECK (from_status IN ('none','pending','in_progress')),
  to_status TEXT NOT NULL CHECK (to_status IN ('pending','in_progress','completed')),
  actor_id BIGINT NOT NULL REFERENCES users(id),
  details JSONB NOT NULL,
  occurred_at TIMESTAMPTZ NOT NULL,
  FOREIGN KEY (recovery_job_id, batch_id)
    REFERENCES burn_recovery_jobs(id, batch_id) ON DELETE CASCADE,
  CHECK (
    (event_type = 'requested' AND from_status = 'none' AND to_status = 'pending')
    OR (event_type = 'claimed' AND from_status IN ('pending','in_progress') AND to_status = 'in_progress')
    OR (event_type = 'completed' AND from_status = 'in_progress' AND to_status = 'completed')
  )
);
CREATE INDEX IF NOT EXISTS burn_recovery_events_order_idx
  ON burn_recovery_events(recovery_job_id, occurred_at, id);
