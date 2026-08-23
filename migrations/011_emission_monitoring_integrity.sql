CREATE EXTENSION IF NOT EXISTS btree_gist;

DO $$
DECLARE
  conflict_text TEXT;
BEGIN
  SELECT format('limit %s has invalid range or value', id)
  INTO conflict_text
  FROM emission_limits
  WHERE limit_value <= 0
     OR btrim(pollutant) = ''
     OR btrim(unit) = ''
     OR (valid_until IS NOT NULL AND valid_until <= valid_from)
  ORDER BY id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'emission upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('limits %s and %s overlap for plant %s pollutant %L', left_limit.id, right_limit.id, left_limit.plant_id, left_limit.pollutant)
  INTO conflict_text
  FROM emission_limits left_limit
  JOIN emission_limits right_limit
    ON right_limit.plant_id = left_limit.plant_id
   AND right_limit.pollutant = left_limit.pollutant
   AND right_limit.id > left_limit.id
   AND tstzrange(right_limit.valid_from, COALESCE(right_limit.valid_until, 'infinity'::timestamptz), '[)') &&
       tstzrange(left_limit.valid_from, COALESCE(left_limit.valid_until, 'infinity'::timestamptz), '[)')
  ORDER BY left_limit.id, right_limit.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23P01', MESSAGE = 'emission upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('sample %s cannot be mapped to exactly one matching limit', sample.id)
  INTO conflict_text
  FROM emission_samples sample
  JOIN incineration_batches batch ON batch.id = sample.batch_id
  LEFT JOIN emission_limits emission_limit
    ON emission_limit.plant_id = batch.plant_id
   AND emission_limit.pollutant = sample.pollutant
   AND emission_limit.unit = sample.unit
   AND emission_limit.valid_from <= sample.sampled_at
   AND (emission_limit.valid_until IS NULL OR emission_limit.valid_until > sample.sampled_at)
  GROUP BY sample.id
  HAVING count(emission_limit.id) <> 1
  ORDER BY sample.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'emission upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('sample %s verdict does not match its historical limit', sample.id)
  INTO conflict_text
  FROM emission_samples sample
  JOIN incineration_batches batch ON batch.id = sample.batch_id
  JOIN emission_limits emission_limit
    ON emission_limit.plant_id = batch.plant_id
   AND emission_limit.pollutant = sample.pollutant
   AND emission_limit.unit = sample.unit
   AND emission_limit.valid_from <= sample.sampled_at
   AND (emission_limit.valid_until IS NULL OR emission_limit.valid_until > sample.sampled_at)
  WHERE sample.verdict <> CASE WHEN sample.value > emission_limit.limit_value THEN 'exceeded' ELSE 'within_limit' END
     OR sample.value < 0
  ORDER BY sample.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'emission upgrade conflict: ' || conflict_text;
  END IF;
END
$$;

ALTER TABLE emission_limits
  ADD CONSTRAINT emission_limits_value_ck CHECK (limit_value > 0),
  ADD CONSTRAINT emission_limits_identity_ck CHECK (btrim(pollutant) <> '' AND btrim(unit) <> ''),
  ADD CONSTRAINT emission_limits_interval_ck CHECK (valid_until IS NULL OR valid_until > valid_from),
  ADD CONSTRAINT emission_limits_id_plant_uk UNIQUE (id, plant_id),
  ADD CONSTRAINT emission_limits_binding_uk UNIQUE (id, plant_id, pollutant, unit, limit_value),
  ADD CONSTRAINT emission_limits_no_overlap_excl
    EXCLUDE USING gist (
      plant_id WITH =,
      pollutant WITH =,
      tstzrange(valid_from, COALESCE(valid_until, 'infinity'::timestamptz), '[)') WITH &&
    );

ALTER TABLE emission_samples
  ADD COLUMN plant_id BIGINT,
  ADD COLUMN limit_id BIGINT,
  ADD COLUMN limit_value NUMERIC(14,5),
  ADD COLUMN request_key TEXT,
  ADD COLUMN request_hash TEXT,
  ADD COLUMN recorded_by BIGINT;

WITH historical_mapping AS (
  SELECT sample.id AS sample_id,
         batch.plant_id,
         emission_limit.id AS limit_id,
         emission_limit.limit_value
  FROM emission_samples sample
  JOIN incineration_batches batch ON batch.id = sample.batch_id
  JOIN emission_limits emission_limit
    ON emission_limit.plant_id = batch.plant_id
   AND emission_limit.pollutant = sample.pollutant
   AND emission_limit.unit = sample.unit
   AND emission_limit.valid_from <= sample.sampled_at
   AND (emission_limit.valid_until IS NULL OR emission_limit.valid_until > sample.sampled_at)
)
UPDATE emission_samples sample
SET plant_id = mapping.plant_id,
    limit_id = mapping.limit_id,
    limit_value = mapping.limit_value,
    request_key = 'legacy:' || sample.id::text,
    request_hash = 'legacy:' || sample.id::text
FROM historical_mapping mapping
WHERE mapping.sample_id = sample.id;

ALTER TABLE emission_samples
  ALTER COLUMN plant_id SET NOT NULL,
  ALTER COLUMN limit_id SET NOT NULL,
  ALTER COLUMN limit_value SET NOT NULL,
  ALTER COLUMN request_key SET NOT NULL,
  ALTER COLUMN request_hash SET NOT NULL,
  ADD CONSTRAINT emission_samples_value_ck CHECK (value >= 0),
  ADD CONSTRAINT emission_samples_limit_value_ck CHECK (limit_value > 0),
  ADD CONSTRAINT emission_samples_request_key_ck CHECK (btrim(request_key) <> '' AND length(request_key) <= 200),
  ADD CONSTRAINT emission_samples_request_hash_ck CHECK (btrim(request_hash) <> ''),
  ADD CONSTRAINT emission_samples_id_binding_uk UNIQUE (id, plant_id, batch_id, pollutant, value, limit_value),
  ADD CONSTRAINT emission_samples_batch_plant_fk
    FOREIGN KEY (batch_id, plant_id) REFERENCES incineration_batches(id, plant_id) ON DELETE RESTRICT,
  ADD CONSTRAINT emission_samples_limit_binding_fk
    FOREIGN KEY (limit_id, plant_id, pollutant, unit, limit_value)
    REFERENCES emission_limits(id, plant_id, pollutant, unit, limit_value) ON DELETE RESTRICT,
  ADD CONSTRAINT emission_samples_recorder_plant_fk
    FOREIGN KEY (recorded_by, plant_id) REFERENCES users(id, plant_id) ON DELETE RESTRICT,
  ADD CONSTRAINT emission_samples_batch_request_uk UNIQUE (batch_id, request_key);

CREATE TABLE emission_alerts (
  id BIGSERIAL PRIMARY KEY,
  sample_id BIGINT NOT NULL,
  plant_id BIGINT NOT NULL,
  batch_id BIGINT NOT NULL,
  pollutant TEXT NOT NULL,
  observed_value NUMERIC(14,5) NOT NULL,
  limit_value NUMERIC(14,5) NOT NULL,
  status TEXT NOT NULL,
  version BIGINT NOT NULL DEFAULT 1,
  opened_at TIMESTAMPTZ NOT NULL,
  acknowledged_at TIMESTAMPTZ,
  acknowledged_by BIGINT,
  resolved_at TIMESTAMPTZ,
  resolved_by BIGINT,
  CONSTRAINT emission_alerts_sample_uk UNIQUE (sample_id),
  CONSTRAINT emission_alerts_status_ck CHECK (status IN ('open', 'acknowledged', 'resolved')),
  CONSTRAINT emission_alerts_version_ck CHECK (version > 0),
  CONSTRAINT emission_alerts_values_ck CHECK (observed_value > limit_value AND limit_value > 0),
  CONSTRAINT emission_alerts_lifecycle_ck CHECK (
    (status = 'open' AND acknowledged_at IS NULL AND acknowledged_by IS NULL AND resolved_at IS NULL AND resolved_by IS NULL)
    OR (status = 'acknowledged' AND acknowledged_at IS NOT NULL AND acknowledged_by IS NOT NULL AND resolved_at IS NULL AND resolved_by IS NULL)
    OR (status = 'resolved' AND acknowledged_at IS NOT NULL AND acknowledged_by IS NOT NULL AND resolved_at IS NOT NULL AND resolved_by IS NOT NULL AND resolved_at >= acknowledged_at)
  ),
  CONSTRAINT emission_alerts_sample_binding_fk
    FOREIGN KEY (sample_id, plant_id, batch_id, pollutant, observed_value, limit_value)
    REFERENCES emission_samples(id, plant_id, batch_id, pollutant, value, limit_value) ON DELETE RESTRICT,
  CONSTRAINT emission_alerts_acknowledger_plant_fk
    FOREIGN KEY (acknowledged_by, plant_id) REFERENCES users(id, plant_id) ON DELETE RESTRICT,
  CONSTRAINT emission_alerts_resolver_plant_fk
    FOREIGN KEY (resolved_by, plant_id) REFERENCES users(id, plant_id) ON DELETE RESTRICT
);

INSERT INTO emission_alerts(
  sample_id, plant_id, batch_id, pollutant, observed_value,
  limit_value, status, version, opened_at
)
SELECT id, plant_id, batch_id, pollutant, value,
       limit_value, 'open', 1, sampled_at
FROM emission_samples
WHERE verdict = 'exceeded';

CREATE INDEX emission_samples_plant_time_idx
  ON emission_samples(plant_id, sampled_at DESC, id DESC);

CREATE INDEX emission_alerts_open_idx
  ON emission_alerts(plant_id, opened_at, id)
  WHERE status IN ('open', 'acknowledged');

CREATE FUNCTION gofire_reject_emission_sample_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'emission samples are immutable';
END
$$;

CREATE TRIGGER emission_samples_immutable_trigger
BEFORE UPDATE OR DELETE ON emission_samples
FOR EACH ROW EXECUTE FUNCTION gofire_reject_emission_sample_mutation();
