-- Refuse ambiguous historical data before changing any authoritative columns.
DO $$
DECLARE
  conflict_text TEXT;
BEGIN
  SELECT format('contract %s external reference %L has multiple active deliveries', contract_id, external_ref)
  INTO conflict_text
  FROM waste_deliveries
  WHERE status <> 'cancelled'
  GROUP BY contract_id, external_ref
  HAVING count(*) > 1
  ORDER BY contract_id, external_ref
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23505', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('plant %s has invalid timezone %L', p.id, p.timezone)
  INTO conflict_text
  FROM plants p
  WHERE NOT EXISTS (SELECT 1 FROM pg_timezone_names z WHERE z.name = p.timezone)
  ORDER BY p.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('window %s crosses the plant service date boundary', w.id)
  INTO conflict_text
  FROM intake_capacity_windows w
  JOIN plants p ON p.id = w.plant_id
  WHERE (w.starts_at AT TIME ZONE p.timezone)::date <>
        ((w.ends_at - interval '1 microsecond') AT TIME ZONE p.timezone)::date
  ORDER BY w.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('windows %s and %s overlap for plant %s', left_window.id, right_window.id, left_window.plant_id)
  INTO conflict_text
  FROM intake_capacity_windows left_window
  JOIN intake_capacity_windows right_window
    ON right_window.plant_id = left_window.plant_id
   AND right_window.id > left_window.id
   AND tstzrange(right_window.starts_at, right_window.ends_at, '[)') &&
       tstzrange(left_window.starts_at, left_window.ends_at, '[)')
  ORDER BY left_window.id, right_window.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23P01', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('window %s creator %s belongs to another plant', w.id, w.created_by)
  INTO conflict_text
  FROM intake_capacity_windows w
  JOIN users u ON u.id = w.created_by
  WHERE u.plant_id <> w.plant_id
  ORDER BY w.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23503', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('batch %s and delivery %s belong to different plants', b.id, d.id)
  INTO conflict_text
  FROM incineration_batches b
  JOIN waste_deliveries d ON d.id = b.delivery_id
  JOIN waste_contracts c ON c.id = d.contract_id
  WHERE b.plant_id <> c.plant_id
  ORDER BY b.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23503', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('%s %s has weight that cannot be represented as whole grams', source_name, source_id)
  INTO conflict_text
  FROM (
    SELECT 'contract'::text AS source_name, id AS source_id, max_daily_kg AS kilograms FROM waste_contracts
    UNION ALL
    SELECT 'delivery', id, declared_kg FROM waste_deliveries
    UNION ALL
    SELECT 'capacity window', id, capacity_kg FROM intake_capacity_windows
    UNION ALL
    SELECT 'capacity window reservation', id, reserved_kg FROM intake_capacity_windows
    UNION ALL
    SELECT 'reservation', id, reserved_kg FROM intake_reservations
  ) weights
  WHERE kilograms * 1000 <> trunc(kilograms * 1000)
     OR kilograms * 1000 > 9223372036854775807::numeric
  ORDER BY source_name, source_id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '22003', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('reservation %s crosses window, contract, or owner plants', r.id)
  INTO conflict_text
  FROM intake_reservations r
  JOIN intake_capacity_windows w ON w.id = r.window_id
  JOIN waste_contracts c ON c.id = r.contract_id
  JOIN users owner_user ON owner_user.id = r.owner_id
  LEFT JOIN users cancelling_user ON cancelling_user.id = r.cancelled_by
  WHERE c.plant_id <> w.plant_id
     OR owner_user.plant_id <> w.plant_id
     OR (r.cancelled_by IS NOT NULL AND cancelling_user.plant_id <> w.plant_id)
  ORDER BY r.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23503', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('window %s reserved kilograms do not match active reservations', w.id)
  INTO conflict_text
  FROM intake_capacity_windows w
  LEFT JOIN LATERAL (
    SELECT COALESCE(sum(r.reserved_kg), 0) AS active_kg
    FROM intake_reservations r
    WHERE r.window_id = w.id AND r.status = 'reserved'
  ) totals ON true
  WHERE w.reserved_kg <> totals.active_kg
  ORDER BY w.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('contract %s exceeds daily capacity on %s', r.contract_id,
                (w.starts_at AT TIME ZONE p.timezone)::date)
  INTO conflict_text
  FROM intake_reservations r
  JOIN intake_capacity_windows w ON w.id = r.window_id
  JOIN plants p ON p.id = w.plant_id
  JOIN waste_contracts c ON c.id = r.contract_id
  WHERE r.status = 'reserved'
  GROUP BY r.contract_id, (w.starts_at AT TIME ZONE p.timezone)::date, c.max_daily_kg
  HAVING sum(r.reserved_kg) > c.max_daily_kg
  ORDER BY r.contract_id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('contract %s external reference %L has multiple active reservations', contract_id, external_ref)
  INTO conflict_text
  FROM intake_reservations
  WHERE status = 'reserved'
  GROUP BY contract_id, external_ref
  HAVING count(*) > 1
  ORDER BY contract_id, external_ref
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23505', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('delivery %s has ambiguous reservation bindings', d.id)
  INTO conflict_text
  FROM waste_deliveries d
  JOIN intake_reservations r
    ON r.contract_id = d.contract_id AND r.external_ref = d.external_ref
  GROUP BY d.id
  HAVING count(*) > 1
      OR count(DISTINCT r.reserved_kg) > 1
      OR count(DISTINCT r.window_id) > 1
  ORDER BY d.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23505', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('delivery %s is bound to reservations on multiple service dates or plants', d.id)
  INTO conflict_text
  FROM waste_deliveries d
  JOIN intake_reservations r
    ON r.contract_id = d.contract_id AND r.external_ref = d.external_ref
  JOIN intake_capacity_windows w ON w.id = r.window_id
  JOIN plants p ON p.id = w.plant_id
  GROUP BY d.id
  HAVING count(DISTINCT w.plant_id) > 1
      OR count(DISTINCT (w.starts_at AT TIME ZONE p.timezone)::date) > 1
  ORDER BY d.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23505', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;

  SELECT format('reservation %s is incompatible with existing delivery %s', r.id, d.id)
  INTO conflict_text
  FROM intake_reservations r
  JOIN waste_deliveries d
    ON d.contract_id = r.contract_id AND d.external_ref = r.external_ref
  WHERE d.declared_kg <> r.reserved_kg
     OR (r.status = 'reserved' AND d.status = 'cancelled')
     OR (r.status = 'cancelled' AND d.status <> 'cancelled')
  ORDER BY r.id
  LIMIT 1;
  IF conflict_text IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23505', MESSAGE = 'intake capacity upgrade conflict: ' || conflict_text;
  END IF;
END
$$;

ALTER TABLE users
  ADD CONSTRAINT users_id_plant_uk UNIQUE (id, plant_id);

ALTER TABLE waste_contracts
  ADD COLUMN max_daily_grams BIGINT;

UPDATE waste_contracts
SET max_daily_grams = (max_daily_kg * 1000)::bigint;

ALTER TABLE waste_contracts
  ALTER COLUMN max_daily_grams SET NOT NULL,
  ADD CONSTRAINT waste_contracts_max_daily_grams_ck CHECK (max_daily_grams > 0),
  ADD CONSTRAINT waste_contracts_id_plant_uk UNIQUE (id, plant_id),
  DROP COLUMN max_daily_kg;

ALTER TABLE waste_deliveries
  ADD COLUMN plant_id BIGINT,
  ADD COLUMN service_date DATE,
  ADD COLUMN declared_grams BIGINT;

UPDATE waste_deliveries d
SET plant_id = c.plant_id,
    declared_grams = (d.declared_kg * 1000)::bigint
FROM waste_contracts c
WHERE c.id = d.contract_id;

CREATE OR REPLACE FUNCTION gofire_set_delivery_plant()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
  contract_plant_id BIGINT;
BEGIN
  SELECT plant_id INTO contract_plant_id FROM waste_contracts WHERE id = NEW.contract_id;
  IF contract_plant_id IS NULL THEN
    RAISE EXCEPTION USING ERRCODE = '23503', MESSAGE = 'waste delivery contract does not exist';
  END IF;
  IF NEW.plant_id IS NOT NULL AND NEW.plant_id <> contract_plant_id THEN
    RAISE EXCEPTION USING ERRCODE = '23503', MESSAGE = 'waste delivery contract belongs to another plant';
  END IF;
  NEW.plant_id := contract_plant_id;
  RETURN NEW;
END
$$;

CREATE TRIGGER waste_deliveries_set_plant_trigger
BEFORE INSERT OR UPDATE OF contract_id, plant_id ON waste_deliveries
FOR EACH ROW EXECUTE FUNCTION gofire_set_delivery_plant();

ALTER TABLE waste_deliveries
  ALTER COLUMN plant_id SET NOT NULL,
  ALTER COLUMN declared_grams SET NOT NULL,
  ADD CONSTRAINT waste_deliveries_declared_grams_ck CHECK (declared_grams > 0),
  ADD CONSTRAINT waste_deliveries_contract_plant_fk
    FOREIGN KEY (contract_id, plant_id) REFERENCES waste_contracts(id, plant_id) ON DELETE RESTRICT,
  ADD CONSTRAINT waste_deliveries_id_plant_uk UNIQUE (id, plant_id),
  ADD CONSTRAINT waste_deliveries_id_plant_contract_uk UNIQUE (id, plant_id, contract_id),
    ADD CONSTRAINT waste_deliveries_capacity_binding_uk
    UNIQUE (id, contract_id, plant_id, service_date, external_ref, declared_grams),
    DROP COLUMN declared_kg;

ALTER TABLE waste_deliveries
  DROP CONSTRAINT waste_deliveries_contract_id_external_ref_key;

CREATE UNIQUE INDEX waste_deliveries_active_external_ref_uidx
  ON waste_deliveries(contract_id, external_ref)
  WHERE status <> 'cancelled';

ALTER TABLE incineration_batches
  ADD CONSTRAINT incineration_batches_delivery_plant_fk
    FOREIGN KEY (delivery_id, plant_id) REFERENCES waste_deliveries(id, plant_id) ON DELETE RESTRICT;

ALTER TABLE intake_capacity_windows
  ADD COLUMN service_date DATE,
  ADD COLUMN service_timezone TEXT,
  ADD COLUMN capacity_grams BIGINT,
  ADD COLUMN reserved_grams BIGINT;

UPDATE intake_capacity_windows w
SET service_timezone = p.timezone,
    service_date = (w.starts_at AT TIME ZONE p.timezone)::date,
    capacity_grams = (w.capacity_kg * 1000)::bigint,
    reserved_grams = (w.reserved_kg * 1000)::bigint
FROM plants p
WHERE p.id = w.plant_id;

ALTER TABLE intake_capacity_windows
  ALTER COLUMN service_date SET NOT NULL,
  ALTER COLUMN service_timezone SET NOT NULL,
  ALTER COLUMN capacity_grams SET NOT NULL,
  ALTER COLUMN reserved_grams SET NOT NULL,
  ADD CONSTRAINT intake_capacity_windows_grams_ck CHECK (capacity_grams > 0),
  ADD CONSTRAINT intake_capacity_windows_reserved_grams_ck
    CHECK (reserved_grams >= 0 AND reserved_grams <= capacity_grams),
  ADD CONSTRAINT intake_capacity_windows_id_plant_uk UNIQUE (id, plant_id),
  ADD CONSTRAINT intake_capacity_windows_id_plant_date_uk UNIQUE (id, plant_id, service_date),
  ADD CONSTRAINT intake_capacity_windows_creator_plant_fk
    FOREIGN KEY (created_by, plant_id) REFERENCES users(id, plant_id) ON DELETE RESTRICT;

CREATE OR REPLACE FUNCTION gofire_freeze_intake_window_service_date()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
  plant_timezone TEXT;
BEGIN
  IF TG_OP = 'INSERT' THEN
    SELECT timezone INTO plant_timezone FROM plants WHERE id = NEW.plant_id;
    IF plant_timezone IS NULL THEN
      RAISE EXCEPTION USING ERRCODE = '23503', MESSAGE = 'capacity window plant does not exist';
    END IF;
    NEW.service_timezone := plant_timezone;
    NEW.service_date := (NEW.starts_at AT TIME ZONE plant_timezone)::date;
  ELSIF NEW.plant_id <> OLD.plant_id OR NEW.starts_at <> OLD.starts_at THEN
    SELECT timezone INTO plant_timezone FROM plants WHERE id = NEW.plant_id;
    IF plant_timezone IS NULL THEN
      RAISE EXCEPTION USING ERRCODE = '23503', MESSAGE = 'capacity window plant does not exist';
    END IF;
    NEW.service_timezone := plant_timezone;
    NEW.service_date := (NEW.starts_at AT TIME ZONE plant_timezone)::date;
  ELSIF NEW.service_date <> OLD.service_date OR NEW.service_timezone <> OLD.service_timezone THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'capacity window service date is immutable';
  END IF;
  IF NEW.service_date <> ((NEW.ends_at - interval '1 microsecond') AT TIME ZONE NEW.service_timezone)::date THEN
    RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'capacity window must stay within one plant service date';
  END IF;
  RETURN NEW;
END
$$;

CREATE TRIGGER intake_capacity_windows_freeze_service_date_trigger
BEFORE INSERT OR UPDATE OF plant_id, starts_at, ends_at, service_date, service_timezone ON intake_capacity_windows
FOR EACH ROW EXECUTE FUNCTION gofire_freeze_intake_window_service_date();

ALTER TABLE intake_capacity_windows
  ADD CONSTRAINT intake_capacity_windows_no_overlap_excl
  EXCLUDE USING gist (
    int8range(plant_id, plant_id, '[]') WITH &&,
    tstzrange(starts_at, ends_at, '[)') WITH &&
  );

ALTER TABLE intake_capacity_windows
  DROP CONSTRAINT intake_capacity_windows_plant_interval_uk,
  DROP CONSTRAINT intake_capacity_windows_capacity_ck,
  DROP CONSTRAINT intake_capacity_windows_reserved_ck,
  DROP COLUMN capacity_kg,
  DROP COLUMN reserved_kg;

ALTER TABLE intake_reservations
  ADD COLUMN plant_id BIGINT,
  ADD COLUMN service_date DATE,
  ADD COLUMN delivery_id BIGINT,
  ADD COLUMN reserved_grams BIGINT;

UPDATE intake_reservations r
SET plant_id = w.plant_id,
    service_date = w.service_date,
    reserved_grams = (r.reserved_kg * 1000)::bigint
FROM intake_capacity_windows w
WHERE w.id = r.window_id;

CREATE TABLE intake_contract_daily_capacity (
  plant_id BIGINT NOT NULL,
  contract_id BIGINT NOT NULL,
  service_date DATE NOT NULL,
  limit_grams BIGINT NOT NULL,
  reserved_grams BIGINT NOT NULL DEFAULT 0,
  version BIGINT NOT NULL DEFAULT 1,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT intake_contract_daily_capacity_pk PRIMARY KEY (plant_id, contract_id, service_date),
  CONSTRAINT intake_contract_daily_capacity_limit_ck CHECK (limit_grams > 0),
  CONSTRAINT intake_contract_daily_capacity_reserved_ck
    CHECK (reserved_grams >= 0 AND reserved_grams <= limit_grams),
  CONSTRAINT intake_contract_daily_capacity_version_ck CHECK (version > 0),
  CONSTRAINT intake_contract_daily_capacity_contract_plant_fk
    FOREIGN KEY (contract_id, plant_id) REFERENCES waste_contracts(id, plant_id) ON DELETE RESTRICT
);

INSERT INTO intake_contract_daily_capacity(
  plant_id,contract_id,service_date,limit_grams,reserved_grams,version,created_at,updated_at
)
SELECT r.plant_id,r.contract_id,r.service_date,c.max_daily_grams,
       sum(CASE WHEN r.status = 'reserved' THEN r.reserved_grams ELSE 0 END),1,
       min(r.created_at),max(r.updated_at)
FROM intake_reservations r
JOIN waste_contracts c ON c.id = r.contract_id AND c.plant_id = r.plant_id
GROUP BY r.plant_id,r.contract_id,r.service_date,c.max_daily_grams;

INSERT INTO waste_deliveries(
  contract_id,plant_id,service_date,external_ref,status,declared_grams,created_at
)
SELECT contract_id,plant_id,service_date,external_ref,
       CASE WHEN status = 'reserved' THEN 'scheduled' ELSE 'cancelled' END,
       reserved_grams,created_at
FROM intake_reservations
WHERE NOT EXISTS (
  SELECT 1 FROM waste_deliveries existing
  WHERE existing.contract_id = intake_reservations.contract_id
    AND existing.external_ref = intake_reservations.external_ref
)
ORDER BY id;

UPDATE waste_deliveries d
SET service_date = r.service_date
FROM intake_reservations r
WHERE d.contract_id = r.contract_id
  AND d.external_ref = r.external_ref
  AND d.service_date IS NULL;

UPDATE intake_reservations r
SET delivery_id = d.id
FROM waste_deliveries d
WHERE d.contract_id = r.contract_id
  AND d.plant_id = r.plant_id
  AND d.service_date = r.service_date
  AND d.external_ref = r.external_ref
  AND d.declared_grams = r.reserved_grams;

ALTER TABLE intake_reservations
  ALTER COLUMN plant_id SET NOT NULL,
  ALTER COLUMN service_date SET NOT NULL,
  ALTER COLUMN delivery_id SET NOT NULL,
  ALTER COLUMN reserved_grams SET NOT NULL,
  ADD CONSTRAINT intake_reservations_reserved_grams_ck CHECK (reserved_grams > 0),
  ADD CONSTRAINT intake_reservations_delivery_uk UNIQUE (delivery_id),
  ADD CONSTRAINT intake_reservations_window_plant_date_fk
    FOREIGN KEY (window_id, plant_id, service_date)
    REFERENCES intake_capacity_windows(id, plant_id, service_date) ON DELETE RESTRICT,
  ADD CONSTRAINT intake_reservations_contract_plant_fk
    FOREIGN KEY (contract_id, plant_id) REFERENCES waste_contracts(id, plant_id) ON DELETE RESTRICT,
  ADD CONSTRAINT intake_reservations_owner_plant_fk
    FOREIGN KEY (owner_id, plant_id) REFERENCES users(id, plant_id) ON DELETE RESTRICT,
  ADD CONSTRAINT intake_reservations_cancelled_by_plant_fk
    FOREIGN KEY (cancelled_by, plant_id) REFERENCES users(id, plant_id) ON DELETE RESTRICT,
  ADD CONSTRAINT intake_reservations_daily_capacity_fk
    FOREIGN KEY (plant_id, contract_id, service_date)
    REFERENCES intake_contract_daily_capacity(plant_id, contract_id, service_date) ON DELETE RESTRICT,
  ADD CONSTRAINT intake_reservations_delivery_binding_fk
    FOREIGN KEY (delivery_id, contract_id, plant_id, service_date, external_ref, reserved_grams)
    REFERENCES waste_deliveries(id, contract_id, plant_id, service_date, external_ref, declared_grams)
    ON DELETE RESTRICT;

DROP INDEX intake_reservations_owner_cancel_request_uidx;
CREATE UNIQUE INDEX intake_reservations_actor_cancel_request_uidx
  ON intake_reservations(cancelled_by, cancel_request_key)
  WHERE cancel_request_key IS NOT NULL;

ALTER TABLE intake_reservations
  DROP CONSTRAINT intake_reservations_weight_ck,
  DROP COLUMN reserved_kg;

CREATE INDEX intake_contract_daily_capacity_service_date_idx
  ON intake_contract_daily_capacity(plant_id, service_date, contract_id);

CREATE INDEX intake_reservations_delivery_status_idx
  ON intake_reservations(delivery_id, status);
