CREATE TABLE IF NOT EXISTS plants (
  id BIGSERIAL PRIMARY KEY,
  code TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  timezone TEXT NOT NULL DEFAULT 'Asia/Shanghai',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS users (
  id BIGSERIAL PRIMARY KEY,
  plant_id BIGINT NOT NULL REFERENCES plants(id),
  username TEXT NOT NULL UNIQUE,
  role TEXT NOT NULL CHECK (role IN ('operator','compliance','maintenance','admin')),
  password_hash TEXT NOT NULL,
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS sessions (
  id UUID PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id),
  expires_at TIMESTAMPTZ NOT NULL,
  revoked_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS sessions_user_expiry_idx ON sessions(user_id, expires_at);
CREATE TABLE IF NOT EXISTS waste_contracts (
  id BIGSERIAL PRIMARY KEY,
  plant_id BIGINT NOT NULL REFERENCES plants(id),
  supplier TEXT NOT NULL,
  permit_no TEXT NOT NULL,
  max_daily_kg NUMERIC(14,3) NOT NULL CHECK (max_daily_kg > 0),
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (plant_id, permit_no)
);
CREATE TABLE IF NOT EXISTS waste_deliveries (
  id BIGSERIAL PRIMARY KEY,
  contract_id BIGINT NOT NULL REFERENCES waste_contracts(id),
  external_ref TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('scheduled','arrived','accepted','rejected','cancelled')),
  declared_kg NUMERIC(14,3) NOT NULL CHECK (declared_kg > 0),
  arrived_at TIMESTAMPTZ,
  accepted_at TIMESTAMPTZ,
  version BIGINT NOT NULL DEFAULT 1,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(contract_id, external_ref)
);
CREATE INDEX IF NOT EXISTS deliveries_status_idx ON waste_deliveries(status, created_at);
CREATE TABLE IF NOT EXISTS weighings (
  id BIGSERIAL PRIMARY KEY,
  delivery_id BIGINT NOT NULL REFERENCES waste_deliveries(id),
  gross_kg NUMERIC(14,3) NOT NULL,
  tare_kg NUMERIC(14,3) NOT NULL,
  net_kg NUMERIC(14,3) GENERATED ALWAYS AS (gross_kg - tare_kg) STORED,
  operator_id BIGINT NOT NULL REFERENCES users(id),
  measured_at TIMESTAMPTZ NOT NULL,
  UNIQUE(delivery_id)
);
CREATE TABLE IF NOT EXISTS incineration_batches (
  id BIGSERIAL PRIMARY KEY,
  plant_id BIGINT NOT NULL REFERENCES plants(id),
  delivery_id BIGINT NOT NULL REFERENCES waste_deliveries(id),
  furnace_no TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('queued','feeding','burning','cooling','completed','aborted')),
  started_at TIMESTAMPTZ,
  completed_at TIMESTAMPTZ,
  version BIGINT NOT NULL DEFAULT 1,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(delivery_id)
);
CREATE INDEX IF NOT EXISTS batches_status_idx ON incineration_batches(status, created_at);
CREATE TABLE IF NOT EXISTS burn_events (
  id BIGSERIAL PRIMARY KEY,
  batch_id BIGINT NOT NULL REFERENCES incineration_batches(id),
  event_type TEXT NOT NULL,
  payload JSONB NOT NULL,
  occurred_at TIMESTAMPTZ NOT NULL,
  actor_id BIGINT REFERENCES users(id)
);
CREATE TABLE IF NOT EXISTS emission_limits (
  id BIGSERIAL PRIMARY KEY,
  plant_id BIGINT NOT NULL REFERENCES plants(id),
  pollutant TEXT NOT NULL,
  limit_value NUMERIC(14,5) NOT NULL,
  unit TEXT NOT NULL,
  valid_from TIMESTAMPTZ NOT NULL,
  valid_until TIMESTAMPTZ,
  UNIQUE(plant_id, pollutant, valid_from)
);
CREATE TABLE IF NOT EXISTS emission_samples (
  id BIGSERIAL PRIMARY KEY,
  batch_id BIGINT NOT NULL REFERENCES incineration_batches(id),
  pollutant TEXT NOT NULL,
  value NUMERIC(14,5) NOT NULL,
  unit TEXT NOT NULL,
  sampled_at TIMESTAMPTZ NOT NULL,
  verdict TEXT NOT NULL CHECK (verdict IN ('pending','within_limit','exceeded')),
  evaluated_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS emission_samples_batch_idx ON emission_samples(batch_id, sampled_at);
CREATE TABLE IF NOT EXISTS ash_lots (
  id BIGSERIAL PRIMARY KEY,
  batch_id BIGINT NOT NULL REFERENCES incineration_batches(id),
  ash_type TEXT NOT NULL CHECK (ash_type IN ('bottom','fly')),
  kg NUMERIC(14,3) NOT NULL CHECK (kg > 0),
  status TEXT NOT NULL CHECK (status IN ('created','stabilizing','released','quarantined')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS stabilization_runs (
  id BIGSERIAL PRIMARY KEY,
  ash_lot_id BIGINT NOT NULL REFERENCES ash_lots(id),
  status TEXT NOT NULL CHECK (status IN ('queued','running','passed','failed','cancelled')),
  attempt INT NOT NULL DEFAULT 0,
  started_at TIMESTAMPTZ,
  finished_at TIMESTAMPTZ,
  failure_reason TEXT
);
CREATE TABLE IF NOT EXISTS manifests (
  id BIGSERIAL PRIMARY KEY,
  plant_id BIGINT NOT NULL REFERENCES plants(id),
  ash_lot_id BIGINT NOT NULL REFERENCES ash_lots(id),
  manifest_no TEXT NOT NULL UNIQUE,
  destination TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('draft','sealed','in_transit','delivered','voided')),
  sealed_at TIMESTAMPTZ,
  delivered_at TIMESTAMPTZ,
  version BIGINT NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS maintenance_work_orders (
  id BIGSERIAL PRIMARY KEY,
  plant_id BIGINT NOT NULL REFERENCES plants(id),
  asset_code TEXT NOT NULL,
  priority TEXT NOT NULL CHECK(priority IN ('low','normal','high','critical')),
  status TEXT NOT NULL CHECK(status IN ('open','assigned','in_progress','blocked','completed','cancelled')),
  owner_id BIGINT REFERENCES users(id),
  due_at TIMESTAMPTZ,
  version BIGINT NOT NULL DEFAULT 1,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS worker_jobs (
  id BIGSERIAL PRIMARY KEY,
  kind TEXT NOT NULL,
  aggregate_id BIGINT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('queued','leased','succeeded','retryable','failed','cancelled')),
  attempts INT NOT NULL DEFAULT 0,
  available_at TIMESTAMPTZ NOT NULL,
  lease_until TIMESTAMPTZ,
  last_error TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(kind, aggregate_id)
);
CREATE INDEX IF NOT EXISTS worker_jobs_claim_idx ON worker_jobs(status, available_at, lease_until);
CREATE TABLE IF NOT EXISTS audit_events (
  id BIGSERIAL PRIMARY KEY,
  request_id TEXT NOT NULL,
  actor_id BIGINT REFERENCES users(id),
  object_type TEXT NOT NULL,
  object_id TEXT NOT NULL,
  action TEXT NOT NULL,
  result TEXT NOT NULL,
  details JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS audit_object_idx ON audit_events(object_type, object_id, created_at);
CREATE TABLE IF NOT EXISTS idempotency_keys (
  key TEXT PRIMARY KEY,
  request_hash TEXT NOT NULL,
  response JSONB,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at TIMESTAMPTZ NOT NULL
);
