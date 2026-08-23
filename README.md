# gofire

Gofire is a production-oriented waste-incineration operations backend. It tracks waste intake, furnace batches, emissions, ash stabilization, manifests, maintenance, compliance and audit history.

## Run

Set `GOFIRE_DATABASE_URL` to a PostgreSQL DSN, then run `go run ./cmd/server`. The service applies ordered migrations on startup. `GET /healthz` is liveness; `GET /readyz` checks the database.

## Validation

`GOTOOLCHAIN=local go test ./... -count=1`

`GOTOOLCHAIN=local go test -race ./... -count=1`

`GOTOOLCHAIN=local go vet ./...`

`GOTOOLCHAIN=local go build ./...`
