CREATE TABLE IF NOT EXISTS intake_capacity_windows (
  id BIGSERIAL PRIMARY KEY,
  plant_id BIGINT NOT NULL REFERENCES plants(id) ON DELETE RESTRICT,
  created_by BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  starts_at TIMESTAMPTZ NOT NULL,
  ends_at TIMESTAMPTZ NOT NULL,
  capacity_kg NUMERIC(14,3) NOT NULL,
  reserved_kg NUMERIC(14,3) NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'open',
  version BIGINT NOT NULL DEFAULT 1,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT intake_capacity_windows_interval_ck CHECK (ends_at > starts_at),
  CONSTRAINT intake_capacity_windows_capacity_ck CHECK (capacity_kg > 0),
  CONSTRAINT intake_capacity_windows_reserved_ck CHECK (reserved_kg >= 0 AND reserved_kg <= capacity_kg),
  CONSTRAINT intake_capacity_windows_status_ck CHECK (status IN ('open','closed')),
  CONSTRAINT intake_capacity_windows_version_ck CHECK (version > 0),
  CONSTRAINT intake_capacity_windows_plant_interval_uk UNIQUE (plant_id, starts_at, ends_at)
);

CREATE INDEX IF NOT EXISTS intake_capacity_windows_schedule_idx
  ON intake_capacity_windows(plant_id, status, starts_at, ends_at);

CREATE TABLE IF NOT EXISTS intake_reservations (
  id BIGSERIAL PRIMARY KEY,
  window_id BIGINT NOT NULL REFERENCES intake_capacity_windows(id) ON DELETE RESTRICT,
  contract_id BIGINT NOT NULL REFERENCES waste_contracts(id) ON DELETE RESTRICT,
  owner_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  request_key TEXT NOT NULL,
  external_ref TEXT NOT NULL,
  reserved_kg NUMERIC(14,3) NOT NULL,
  status TEXT NOT NULL DEFAULT 'reserved',
  version BIGINT NOT NULL DEFAULT 1,
  cancelled_by BIGINT REFERENCES users(id) ON DELETE RESTRICT,
  cancel_request_key TEXT,
  cancel_expected_version BIGINT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  cancelled_at TIMESTAMPTZ,
  CONSTRAINT intake_reservations_request_key_ck CHECK (btrim(request_key) <> ''),
  CONSTRAINT intake_reservations_external_ref_ck CHECK (btrim(external_ref) <> ''),
  CONSTRAINT intake_reservations_weight_ck CHECK (reserved_kg > 0),
  CONSTRAINT intake_reservations_status_ck CHECK (status IN ('reserved','cancelled')),
  CONSTRAINT intake_reservations_version_ck CHECK (version > 0),
  CONSTRAINT intake_reservations_cancellation_ck CHECK (
    (status = 'reserved' AND cancelled_by IS NULL AND cancel_request_key IS NULL AND cancel_expected_version IS NULL AND cancelled_at IS NULL)
    OR
    (status = 'cancelled' AND cancelled_by IS NOT NULL AND cancel_request_key IS NOT NULL AND btrim(cancel_request_key) <> '' AND cancel_expected_version IS NOT NULL AND cancelled_at IS NOT NULL)
  ),
  CONSTRAINT intake_reservations_owner_request_uk UNIQUE (owner_id, request_key)
);

CREATE INDEX IF NOT EXISTS intake_reservations_window_status_idx
  ON intake_reservations(window_id, status, created_at, id);

CREATE INDEX IF NOT EXISTS intake_reservations_owner_status_idx
  ON intake_reservations(owner_id, status, updated_at, id);

CREATE UNIQUE INDEX IF NOT EXISTS intake_reservations_active_external_uidx
  ON intake_reservations(contract_id, external_ref)
  WHERE status = 'reserved';

CREATE UNIQUE INDEX IF NOT EXISTS intake_reservations_owner_cancel_request_uidx
  ON intake_reservations(owner_id, cancel_request_key)
  WHERE cancel_request_key IS NOT NULL;
