# gofire

Gofire is a production-oriented waste-incineration operations backend. It tracks waste intake, furnace batches, emissions, ash stabilization, manifests, maintenance, compliance and audit history.

## Run

Set `GOFIRE_DATABASE_URL` to a PostgreSQL DSN, then run `go run ./cmd/server`. The service applies ordered migrations on startup. `GET /healthz` is liveness; `GET /readyz` checks the database.

Compliance and admin sessions can record a batch reading with `POST /v1/batches/{batchID}/emissions` and a Bearer token. The endpoint resolves the plant's active pollutant limit, evaluates the reading, and persists it in `emission_samples`.

## Validation

`GOTOOLCHAIN=local go test ./... -count=1`

`GOTOOLCHAIN=local go test -race ./... -count=1`

`GOTOOLCHAIN=local go vet ./...`

`GOTOOLCHAIN=local go build ./...`
