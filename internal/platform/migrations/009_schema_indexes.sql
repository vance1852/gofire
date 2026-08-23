CREATE INDEX IF NOT EXISTS sessions_user_expiry_idx
  ON sessions(user_id, expires_at);

CREATE INDEX IF NOT EXISTS deliveries_status_idx
  ON waste_deliveries(status, created_at);

CREATE INDEX IF NOT EXISTS batches_status_idx
  ON incineration_batches(status, created_at);

CREATE INDEX IF NOT EXISTS emission_samples_batch_idx
  ON emission_samples(batch_id, sampled_at);

CREATE INDEX IF NOT EXISTS worker_jobs_claim_idx
  ON worker_jobs(status, available_at, lease_until);

CREATE INDEX IF NOT EXISTS audit_object_idx
  ON audit_events(object_type, object_id, created_at);
