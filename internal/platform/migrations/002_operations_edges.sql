CREATE TABLE IF NOT EXISTS manifest_checkpoints (
  id BIGSERIAL PRIMARY KEY,
  manifest_id BIGINT NOT NULL REFERENCES manifests(id) ON DELETE CASCADE,
  sequence BIGINT NOT NULL CHECK (sequence > 0),
  location TEXT NOT NULL,
  arrived_at TIMESTAMPTZ NOT NULL,
  signed_by TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (manifest_id, sequence)
);
CREATE INDEX IF NOT EXISTS manifest_checkpoints_order_idx ON manifest_checkpoints(manifest_id, sequence);

CREATE TABLE IF NOT EXISTS maintenance_work_order_events (
  id BIGSERIAL PRIMARY KEY,
  work_order_id BIGINT NOT NULL REFERENCES maintenance_work_orders(id) ON DELETE CASCADE,
  from_status TEXT NOT NULL,
  to_status TEXT NOT NULL,
  owner_id BIGINT REFERENCES users(id),
  occurred_at TIMESTAMPTZ NOT NULL,
  UNIQUE (work_order_id, id)
);
CREATE INDEX IF NOT EXISTS maintenance_work_order_events_order_idx ON maintenance_work_order_events(work_order_id, occurred_at, id);
