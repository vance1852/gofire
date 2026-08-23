DO $$
DECLARE
  conflict_text TEXT;
BEGIN
  SELECT format('work order %s has invalid asset code %L', id, asset_code)
  INTO conflict_text
  FROM maintenance_work_orders
  WHERE length(btrim(asset_code)) NOT BETWEEN 1 AND 96
  ORDER BY id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'maintenance upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('work order %s in status %s lacks historical lifecycle metadata', id, status)
  INTO conflict_text
  FROM maintenance_work_orders
  WHERE status IN ('blocked', 'completed', 'cancelled')
  ORDER BY id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'maintenance upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('work order %s has owner %s incompatible with plant or state', work_order.id, work_order.owner_id)
  INTO conflict_text
  FROM maintenance_work_orders work_order
  LEFT JOIN users owner_user ON owner_user.id = work_order.owner_id
  WHERE (work_order.status = 'open' AND work_order.owner_id IS NOT NULL)
     OR (work_order.status IN ('assigned', 'in_progress') AND work_order.owner_id IS NULL)
     OR (work_order.owner_id IS NOT NULL AND
         (owner_user.id IS NULL OR owner_user.plant_id <> work_order.plant_id OR owner_user.role <> 'maintenance'))
  ORDER BY work_order.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23503', MESSAGE = 'maintenance upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('event %s has unsupported transition %s to %s', id, from_status, to_status)
  INTO conflict_text
  FROM maintenance_work_order_events
  WHERE NOT (
    (from_status = 'open' AND to_status = 'assigned')
    OR (from_status = 'assigned' AND to_status IN ('in_progress', 'blocked', 'cancelled'))
    OR (from_status = 'in_progress' AND to_status IN ('blocked', 'completed', 'cancelled'))
    OR (from_status = 'blocked' AND to_status IN ('in_progress', 'cancelled'))
  )
  ORDER BY id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'maintenance upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('event %s owner %s belongs to another plant', event.id, event.owner_id)
  INTO conflict_text
  FROM maintenance_work_order_events event
  JOIN maintenance_work_orders work_order ON work_order.id = event.work_order_id
  LEFT JOIN users owner_user ON owner_user.id = event.owner_id
  WHERE event.owner_id IS NULL OR owner_user.id IS NULL OR owner_user.plant_id <> work_order.plant_id
  ORDER BY event.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23503', MESSAGE = 'maintenance upgrade conflict: ' || conflict_text;
  END IF;
END
$$;

CREATE TABLE maintenance_assets (
  id BIGSERIAL PRIMARY KEY,
  plant_id BIGINT NOT NULL REFERENCES plants(id),
  code TEXT NOT NULL CHECK (length(btrim(code)) BETWEEN 1 AND 96),
  description TEXT NOT NULL DEFAULT '',
  active BOOLEAN NOT NULL DEFAULT true,
  version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
  UNIQUE (plant_id, code)
);

INSERT INTO maintenance_assets(plant_id, code, description)
SELECT DISTINCT plant_id, asset_code, 'Migrated maintenance asset'
FROM maintenance_work_orders
ON CONFLICT (plant_id, code) DO NOTHING;

ALTER TABLE maintenance_work_orders
  ADD COLUMN updated_at TIMESTAMPTZ,
  ADD COLUMN completed_at TIMESTAMPTZ,
  ADD COLUMN cancelled_at TIMESTAMPTZ,
  ADD COLUMN blocked_reason TEXT,
  ADD COLUMN escalation_level INTEGER NOT NULL DEFAULT 0,
  ADD CONSTRAINT maintenance_work_orders_id_plant_uid UNIQUE (id, plant_id),
  ADD CONSTRAINT maintenance_work_orders_asset_fkey
    FOREIGN KEY (plant_id, asset_code) REFERENCES maintenance_assets(plant_id, code),
  ADD CONSTRAINT maintenance_work_orders_owner_plant_fkey
    FOREIGN KEY (owner_id, plant_id) REFERENCES users(id, plant_id),
  ADD CONSTRAINT maintenance_work_orders_version_check CHECK (version > 0),
  ADD CONSTRAINT maintenance_work_orders_escalation_check CHECK (escalation_level BETWEEN 0 AND 4),
  ADD CONSTRAINT maintenance_work_orders_blocked_reason_check
    CHECK ((status = 'blocked' AND blocked_reason IS NOT NULL AND length(btrim(blocked_reason)) > 0) OR (status <> 'blocked' AND blocked_reason IS NULL)) NOT VALID,
  ADD CONSTRAINT maintenance_work_orders_completed_at_check
    CHECK ((status = 'completed' AND completed_at IS NOT NULL) OR (status <> 'completed' AND completed_at IS NULL)) NOT VALID,
  ADD CONSTRAINT maintenance_work_orders_cancelled_at_check
    CHECK ((status = 'cancelled' AND cancelled_at IS NOT NULL) OR (status <> 'cancelled' AND cancelled_at IS NULL)) NOT VALID;

UPDATE maintenance_work_orders
SET updated_at = COALESCE((
  SELECT max(event.occurred_at)
  FROM maintenance_work_order_events event
  WHERE event.work_order_id = maintenance_work_orders.id
), created_at);

ALTER TABLE maintenance_work_orders
  ALTER COLUMN updated_at SET DEFAULT clock_timestamp(),
  ALTER COLUMN updated_at SET NOT NULL;

ALTER TABLE maintenance_work_orders
  VALIDATE CONSTRAINT maintenance_work_orders_blocked_reason_check;
ALTER TABLE maintenance_work_orders
  VALIDATE CONSTRAINT maintenance_work_orders_completed_at_check;
ALTER TABLE maintenance_work_orders
  VALIDATE CONSTRAINT maintenance_work_orders_cancelled_at_check;

CREATE INDEX maintenance_work_orders_plant_status_due_idx
  ON maintenance_work_orders(plant_id, status, due_at, id);
CREATE INDEX maintenance_work_orders_owner_active_idx
  ON maintenance_work_orders(owner_id, status, id)
  WHERE status IN ('assigned', 'in_progress', 'blocked');

ALTER TABLE maintenance_work_order_events
  ADD COLUMN plant_id BIGINT,
  ADD COLUMN actor_id BIGINT,
  ADD COLUMN request_id TEXT,
  ADD COLUMN action TEXT,
  ADD COLUMN details JSONB;

UPDATE maintenance_work_order_events event
SET plant_id = work_order.plant_id,
    actor_id = event.owner_id,
    request_id = 'legacy-maintenance-event-' || event.id,
    action = 'transition',
    details = '{}'::jsonb
FROM maintenance_work_orders work_order
WHERE work_order.id = event.work_order_id;

ALTER TABLE maintenance_work_order_events
  ALTER COLUMN plant_id SET NOT NULL,
  ALTER COLUMN request_id SET NOT NULL,
  ALTER COLUMN action SET NOT NULL,
  ALTER COLUMN details SET NOT NULL,
  ALTER COLUMN details SET DEFAULT '{}'::jsonb,
  ADD CONSTRAINT maintenance_work_order_events_order_plant_fkey
    FOREIGN KEY (work_order_id, plant_id) REFERENCES maintenance_work_orders(id, plant_id) ON DELETE CASCADE,
  ADD CONSTRAINT maintenance_work_order_events_actor_plant_fkey
    FOREIGN KEY (actor_id, plant_id) REFERENCES users(id, plant_id),
  ADD CONSTRAINT maintenance_work_order_events_owner_plant_fkey
    FOREIGN KEY (owner_id, plant_id) REFERENCES users(id, plant_id),
  ADD CONSTRAINT maintenance_work_order_events_from_status_check
    CHECK (from_status IN ('open', 'assigned', 'in_progress', 'blocked', 'completed', 'cancelled')),
  ADD CONSTRAINT maintenance_work_order_events_to_status_check
    CHECK (to_status IN ('open', 'assigned', 'in_progress', 'blocked', 'completed', 'cancelled')),
  ADD CONSTRAINT maintenance_work_order_events_request_check CHECK (length(btrim(request_id)) BETWEEN 1 AND 128),
  ADD CONSTRAINT maintenance_work_order_events_action_check CHECK (length(btrim(action)) BETWEEN 1 AND 64);

ALTER TABLE maintenance_work_order_events
  ADD CONSTRAINT maintenance_work_order_events_transition_check CHECK (
    (action = 'transition' AND (
      (from_status = 'open' AND to_status = 'assigned')
      OR (from_status = 'assigned' AND to_status IN ('in_progress', 'blocked', 'cancelled'))
      OR (from_status = 'in_progress' AND to_status IN ('blocked', 'completed', 'cancelled'))
      OR (from_status = 'blocked' AND to_status IN ('in_progress', 'cancelled'))
    ))
    OR (action = 'create' AND from_status = 'open' AND to_status = 'open')
    OR (action = 'assign' AND from_status = 'open' AND to_status = 'assigned')
    OR (action = 'start' AND from_status = 'assigned' AND to_status = 'in_progress')
    OR (action = 'block' AND from_status = 'in_progress' AND to_status = 'blocked')
    OR (action = 'resume' AND from_status = 'blocked' AND to_status = 'in_progress')
    OR (action = 'complete' AND from_status = 'in_progress' AND to_status = 'completed')
    OR (action = 'cancel' AND from_status IN ('open', 'assigned', 'in_progress', 'blocked') AND to_status = 'cancelled')
    OR (action = 'check_passed' AND from_status IN ('in_progress', 'blocked') AND to_status = from_status)
    OR (action = 'check_failed' AND from_status IN ('in_progress', 'blocked') AND to_status = 'blocked')
    OR (action = 'escalate' AND from_status IN ('open', 'assigned', 'in_progress', 'blocked') AND to_status = from_status)
  ),
  ADD CONSTRAINT maintenance_work_order_events_actor_check CHECK (
    (action = 'escalate' AND actor_id IS NULL)
    OR (action <> 'escalate' AND actor_id IS NOT NULL)
  );

CREATE INDEX maintenance_work_order_events_plant_order_idx
  ON maintenance_work_order_events(plant_id, work_order_id, occurred_at, id);

CREATE TABLE maintenance_technicians (
  user_id BIGINT PRIMARY KEY,
  plant_id BIGINT NOT NULL,
  active BOOLEAN NOT NULL DEFAULT true,
  max_active_orders INTEGER NOT NULL DEFAULT 3 CHECK (max_active_orders BETWEEN 1 AND 20),
  version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
  FOREIGN KEY (user_id, plant_id) REFERENCES users(id, plant_id),
  UNIQUE (user_id, plant_id)
);

INSERT INTO maintenance_technicians(user_id, plant_id)
SELECT id, plant_id FROM users WHERE role = 'maintenance'
ON CONFLICT (user_id) DO NOTHING;

CREATE TABLE maintenance_work_order_checks (
  id BIGSERIAL PRIMARY KEY,
  work_order_id BIGINT NOT NULL,
  plant_id BIGINT NOT NULL,
  check_key TEXT NOT NULL CHECK (length(btrim(check_key)) BETWEEN 1 AND 64),
  required BOOLEAN NOT NULL DEFAULT true,
  passed BOOLEAN,
  finding TEXT,
  inspected_by BIGINT,
  inspected_at TIMESTAMPTZ,
  version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
  FOREIGN KEY (work_order_id, plant_id) REFERENCES maintenance_work_orders(id, plant_id) ON DELETE CASCADE,
  FOREIGN KEY (inspected_by, plant_id) REFERENCES users(id, plant_id),
  UNIQUE (work_order_id, check_key),
  CHECK ((passed IS NULL AND inspected_by IS NULL AND inspected_at IS NULL) OR
         (passed IS NOT NULL AND inspected_by IS NOT NULL AND inspected_at IS NOT NULL)),
  CHECK (passed IS DISTINCT FROM false OR (finding IS NOT NULL AND length(btrim(finding)) > 0))
);

CREATE TABLE maintenance_parts_inventory (
  plant_id BIGINT NOT NULL REFERENCES plants(id),
  part_code TEXT NOT NULL CHECK (length(btrim(part_code)) BETWEEN 1 AND 64),
  on_hand BIGINT NOT NULL CHECK (on_hand >= 0),
  reserved BIGINT NOT NULL DEFAULT 0 CHECK (reserved >= 0 AND reserved <= on_hand),
  version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (plant_id, part_code)
);

CREATE TABLE maintenance_work_order_parts (
  work_order_id BIGINT NOT NULL,
  plant_id BIGINT NOT NULL,
  part_code TEXT NOT NULL,
  required_quantity BIGINT NOT NULL CHECK (required_quantity > 0),
  reserved_quantity BIGINT NOT NULL DEFAULT 0 CHECK (reserved_quantity >= 0),
  consumed_quantity BIGINT NOT NULL DEFAULT 0 CHECK (consumed_quantity >= 0),
  FOREIGN KEY (work_order_id, plant_id) REFERENCES maintenance_work_orders(id, plant_id) ON DELETE CASCADE,
  FOREIGN KEY (plant_id, part_code) REFERENCES maintenance_parts_inventory(plant_id, part_code),
  PRIMARY KEY (work_order_id, part_code),
  CHECK (reserved_quantity + consumed_quantity <= required_quantity)
);

CREATE TABLE maintenance_escalation_jobs (
  id BIGSERIAL PRIMARY KEY,
  plant_id BIGINT NOT NULL,
  work_order_id BIGINT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('queued', 'leased', 'retryable', 'succeeded', 'failed', 'cancelled')),
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  available_at TIMESTAMPTZ NOT NULL,
  lease_owner TEXT,
  lease_token_digest BYTEA,
  lease_until TIMESTAMPTZ,
  last_error TEXT,
  version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
  completed_at TIMESTAMPTZ,
  FOREIGN KEY (work_order_id, plant_id) REFERENCES maintenance_work_orders(id, plant_id) ON DELETE CASCADE,
  UNIQUE (work_order_id),
  CHECK (lease_owner IS NULL OR length(btrim(lease_owner)) BETWEEN 1 AND 128),
  CHECK (lease_token_digest IS NULL OR octet_length(lease_token_digest) = 32),
  CHECK (last_error IS NULL OR length(last_error) <= 500),
  CHECK ((status = 'leased' AND lease_owner IS NOT NULL AND lease_token_digest IS NOT NULL AND lease_until IS NOT NULL) OR
         (status <> 'leased' AND lease_owner IS NULL AND lease_token_digest IS NULL AND lease_until IS NULL)),
  CHECK ((status IN ('succeeded', 'failed', 'cancelled') AND completed_at IS NOT NULL) OR
         (status NOT IN ('succeeded', 'failed', 'cancelled') AND completed_at IS NULL))
);

INSERT INTO maintenance_escalation_jobs(plant_id, work_order_id, status, available_at)
SELECT plant_id, id, 'queued', due_at
FROM maintenance_work_orders
WHERE due_at IS NOT NULL AND status NOT IN ('completed', 'cancelled')
ON CONFLICT (work_order_id) DO NOTHING;

CREATE INDEX maintenance_escalation_jobs_claim_idx
  ON maintenance_escalation_jobs(plant_id, status, available_at, lease_until, id);
