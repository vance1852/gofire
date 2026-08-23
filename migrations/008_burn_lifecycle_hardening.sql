DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conrelid = 'users'::regclass AND conname = 'users_id_plant_uk'
  ) THEN
    ALTER TABLE users ADD CONSTRAINT users_id_plant_uk UNIQUE (id, plant_id);
  END IF;
END $$;
CREATE UNIQUE INDEX IF NOT EXISTS incineration_batches_id_plant_id_uidx
  ON incineration_batches(id, plant_id);

ALTER TABLE burn_events ADD COLUMN plant_id BIGINT;
UPDATE burn_events e
SET plant_id = b.plant_id
FROM incineration_batches b
WHERE b.id = e.batch_id;
ALTER TABLE burn_events ALTER COLUMN plant_id SET NOT NULL;
ALTER TABLE burn_events DROP CONSTRAINT IF EXISTS burn_events_batch_id_fkey;
ALTER TABLE burn_events DROP CONSTRAINT IF EXISTS burn_events_actor_id_fkey;
ALTER TABLE burn_events
  ADD CONSTRAINT burn_events_batch_plant_fkey
  FOREIGN KEY (batch_id, plant_id)
  REFERENCES incineration_batches(id, plant_id) ON DELETE CASCADE;
ALTER TABLE burn_events
  ADD CONSTRAINT burn_events_actor_plant_fkey
  FOREIGN KEY (actor_id, plant_id)
  REFERENCES users(id, plant_id);
CREATE INDEX burn_events_plant_batch_order_idx
  ON burn_events(plant_id, batch_id, occurred_at, id);

ALTER TABLE burn_alarms ADD COLUMN plant_id BIGINT;
UPDATE burn_alarms a
SET plant_id = b.plant_id
FROM incineration_batches b
WHERE b.id = a.batch_id;
ALTER TABLE burn_alarms ALTER COLUMN plant_id SET NOT NULL;
ALTER TABLE burn_alarms DROP CONSTRAINT IF EXISTS burn_alarms_batch_id_fkey;
ALTER TABLE burn_alarms DROP CONSTRAINT IF EXISTS burn_alarms_raised_by_fkey;
ALTER TABLE burn_alarms DROP CONSTRAINT IF EXISTS burn_alarms_cleared_by_fkey;
ALTER TABLE burn_alarms
  ADD CONSTRAINT burn_alarms_batch_plant_fkey
  FOREIGN KEY (batch_id, plant_id)
  REFERENCES incineration_batches(id, plant_id) ON DELETE CASCADE;
ALTER TABLE burn_alarms
  ADD CONSTRAINT burn_alarms_raised_by_plant_fkey
  FOREIGN KEY (raised_by, plant_id)
  REFERENCES users(id, plant_id);
ALTER TABLE burn_alarms
  ADD CONSTRAINT burn_alarms_cleared_by_plant_fkey
  FOREIGN KEY (cleared_by, plant_id)
  REFERENCES users(id, plant_id);

ALTER TABLE burn_recovery_jobs ADD COLUMN plant_id BIGINT;
UPDATE burn_recovery_jobs j
SET plant_id = b.plant_id
FROM incineration_batches b
WHERE b.id = j.batch_id;
ALTER TABLE burn_recovery_jobs ALTER COLUMN plant_id SET NOT NULL;
ALTER TABLE burn_recovery_jobs ADD COLUMN lease_token_digest BYTEA;
UPDATE burn_recovery_jobs
SET lease_token_digest = sha256(convert_to(lease_token, 'UTF8'))
WHERE lease_token IS NOT NULL;
ALTER TABLE burn_recovery_jobs DROP CONSTRAINT IF EXISTS burn_recovery_jobs_check;
ALTER TABLE burn_recovery_jobs DROP COLUMN lease_token;
ALTER TABLE burn_recovery_jobs DROP CONSTRAINT IF EXISTS burn_recovery_jobs_batch_id_fkey;
ALTER TABLE burn_recovery_jobs DROP CONSTRAINT IF EXISTS burn_recovery_jobs_requested_by_fkey;
ALTER TABLE burn_recovery_jobs DROP CONSTRAINT IF EXISTS burn_recovery_jobs_assigned_to_fkey;
ALTER TABLE burn_recovery_jobs
  ADD CONSTRAINT burn_recovery_jobs_lifecycle_check CHECK (
    (status = 'pending' AND assigned_to IS NULL AND lease_token_digest IS NULL AND lease_until IS NULL AND completed_at IS NULL)
    OR (status = 'in_progress' AND assigned_to IS NOT NULL AND lease_token_digest IS NOT NULL AND octet_length(lease_token_digest) = 32 AND lease_until IS NOT NULL AND completed_at IS NULL)
    OR (status = 'completed' AND assigned_to IS NULL AND lease_token_digest IS NULL AND lease_until IS NULL AND completed_at IS NOT NULL)
  );
ALTER TABLE burn_recovery_jobs DROP CONSTRAINT IF EXISTS burn_recovery_jobs_reason_check;
ALTER TABLE burn_recovery_jobs
  ADD CONSTRAINT burn_recovery_jobs_reason_check CHECK (btrim(reason) <> '');
ALTER TABLE burn_recovery_jobs
  ADD CONSTRAINT burn_recovery_jobs_batch_plant_fkey
  FOREIGN KEY (batch_id, plant_id)
  REFERENCES incineration_batches(id, plant_id) ON DELETE CASCADE;
ALTER TABLE burn_recovery_jobs
  ADD CONSTRAINT burn_recovery_jobs_requested_by_plant_fkey
  FOREIGN KEY (requested_by, plant_id)
  REFERENCES users(id, plant_id);
ALTER TABLE burn_recovery_jobs
  ADD CONSTRAINT burn_recovery_jobs_assigned_to_plant_fkey
  FOREIGN KEY (assigned_to, plant_id)
  REFERENCES users(id, plant_id);
CREATE UNIQUE INDEX burn_recovery_jobs_id_batch_plant_uidx
  ON burn_recovery_jobs(id, batch_id, plant_id);

ALTER TABLE burn_recovery_events ADD COLUMN plant_id BIGINT;
UPDATE burn_recovery_events e
SET plant_id = j.plant_id
FROM burn_recovery_jobs j
WHERE j.id = e.recovery_job_id AND j.batch_id = e.batch_id;
ALTER TABLE burn_recovery_events ALTER COLUMN plant_id SET NOT NULL;
ALTER TABLE burn_recovery_events DROP CONSTRAINT IF EXISTS burn_recovery_events_recovery_job_id_fkey;
ALTER TABLE burn_recovery_events DROP CONSTRAINT IF EXISTS burn_recovery_events_recovery_job_id_batch_id_fkey;
ALTER TABLE burn_recovery_events DROP CONSTRAINT IF EXISTS burn_recovery_events_batch_id_fkey;
ALTER TABLE burn_recovery_events DROP CONSTRAINT IF EXISTS burn_recovery_events_actor_id_fkey;
ALTER TABLE burn_recovery_events DROP CONSTRAINT IF EXISTS burn_recovery_events_event_type_check;
ALTER TABLE burn_recovery_events DROP CONSTRAINT IF EXISTS burn_recovery_events_from_status_check;
ALTER TABLE burn_recovery_events DROP CONSTRAINT IF EXISTS burn_recovery_events_to_status_check;
ALTER TABLE burn_recovery_events DROP CONSTRAINT IF EXISTS burn_recovery_events_check;
ALTER TABLE burn_recovery_events
  ADD CONSTRAINT burn_recovery_events_event_type_check
  CHECK (event_type IN ('requested','claimed','renewed','released','completed'));
ALTER TABLE burn_recovery_events
  ADD CONSTRAINT burn_recovery_events_from_status_check
  CHECK (from_status IN ('none','pending','in_progress'));
ALTER TABLE burn_recovery_events
  ADD CONSTRAINT burn_recovery_events_to_status_check
  CHECK (to_status IN ('pending','in_progress','completed'));
ALTER TABLE burn_recovery_events
  ADD CONSTRAINT burn_recovery_events_transition_check CHECK (
    (event_type = 'requested' AND from_status = 'none' AND to_status = 'pending')
    OR (event_type = 'claimed' AND from_status IN ('pending','in_progress') AND to_status = 'in_progress')
    OR (event_type = 'renewed' AND from_status = 'in_progress' AND to_status = 'in_progress')
    OR (event_type = 'released' AND from_status = 'in_progress' AND to_status = 'pending')
    OR (event_type = 'completed' AND from_status = 'in_progress' AND to_status = 'completed')
  );
ALTER TABLE burn_recovery_events
  ADD CONSTRAINT burn_recovery_events_job_batch_plant_fkey
  FOREIGN KEY (recovery_job_id, batch_id, plant_id)
  REFERENCES burn_recovery_jobs(id, batch_id, plant_id) ON DELETE CASCADE;
ALTER TABLE burn_recovery_events
  ADD CONSTRAINT burn_recovery_events_batch_plant_fkey
  FOREIGN KEY (batch_id, plant_id)
  REFERENCES incineration_batches(id, plant_id) ON DELETE CASCADE;
ALTER TABLE burn_recovery_events
  ADD CONSTRAINT burn_recovery_events_actor_plant_fkey
  FOREIGN KEY (actor_id, plant_id)
  REFERENCES users(id, plant_id);
CREATE INDEX burn_recovery_events_plant_job_order_idx
  ON burn_recovery_events(plant_id, recovery_job_id, occurred_at, id);
