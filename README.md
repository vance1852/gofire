# gofire

Gofire is a production-oriented waste-incineration operations backend. It tracks waste intake, furnace batches, emissions, ash stabilization, manifests, maintenance, compliance and audit history.

The backend uses PostgreSQL for production state. Ordered SQL migrations are embedded in the server binary and applied transactionally at startup; the copies under `migrations/` are provided for operations review. The service keeps request contexts across HTTP, service and repository calls, and returns request IDs in its JSON error contract.

## Run

Copy the values from `.env.example` into the process environment and set `GOFIRE_DATABASE_URL` to the target PostgreSQL DSN. Start the backend with `make run` or `GOTOOLCHAIN=local go run ./cmd/server`. `GET /healthz` is liveness; `GET /readyz` checks the database.

Compliance and admin sessions can record a batch reading with `POST /v1/batches/{batchID}/emissions`, a Bearer token, and an `Idempotency-Key`. The endpoint resolves the plant's active pollutant limit with PostgreSQL-authoritative time, evaluates and persists the reading, opens an alert for an exceedance, and commits the audit event in the same transaction. Retrying the same payload with the same key returns the original result.

The root `Dockerfile` builds `cmd/server` with Go 1.22 and runs the resulting static binary as a non-root user. Supply the same database environment variables when starting the image.

The server periodically removes expired sessions, old revoked sessions, and stale login-throttle rows in bounded PostgreSQL batches. Configure this lifecycle with `GOFIRE_AUTH_CLEANUP_INTERVAL`, `GOFIRE_AUTH_RETENTION`, and `GOFIRE_AUTH_CLEANUP_BATCH`; database time is authoritative for the retention cutoff.

Set `GOFIRE_RECOVERY_WORKER_USER_ID` and `GOFIRE_RECOVERY_WORKER_PLANT_ID` to enable the in-process burn recovery worker. It claims pending or expired recovery leases and resumes only aborted batches without an active critical alarm; leave both at `0` when recovery is operated manually.

The image also contains `/app/gofire-stabilizer-worker`. Run it as a separate process with the database, worker lease and `GOFIRE_STABILIZER_*` settings. It claims queued ash lots with PostgreSQL-authoritative leases and calls the equipment gateway with a per-attempt idempotency key; cancellation returns unfinished work to the retry lifecycle through the normal finalizer.

## Validation

Run the complete local gates through the Make targets:

```text
make test
make race
make vet
make build
```

PostgreSQL integration tests use `GOFIRE_TEST_DATABASE_URL`. If it is absent, those tests report a skip and must not be cited as database verification.
