# microgrid-dispatch

A self-contained microgrid dispatch service written in Go 1.26 using only the
standard library. It manages power-dispatch tasks assigned to teams and cabins,
monitors battery telemetry against configurable thresholds, and runs background
loops for overdue detection and bounded retry of failed dispatches.

The service listens on **port 58393** by default and requires no external
dependencies or configuration file to run.

## Requirements

- Go 1.26 (toolchain must match `go.mod`)
- Docker (optional, for container builds)

## Build

```sh
go build ./...
go build -o dispatch ./cmd/server
```

## Run

```sh
./dispatch
# or with an optional JSON config file
./dispatch -config config.json
```

Environment overrides (no config file needed):

| Variable              | Purpose                          | Default |
|-----------------------|----------------------------------|---------|
| `MICROGRID_PORT`      | HTTP listen port                 | 58393   |
| `MICROGRID_STORE_PATH`| File path for task snapshots     | (none)  |

## Configuration

`internal/config.Default()` returns a production-ready configuration:

- `http_addr`: `:58393`
- `port`: `58393`
- `retry_max_attempts`: 3
- `retry_interval_sec`: 2
- `overdue_scan_sec`: 30
- `overdue_threshold_sec`: 900
- `freeze_lead_sec`: 1800
- thresholds: voltage/temp (high) and SOC (low) warning and critical limits
- teams: `team-1`, `team-2`, `team-3`
- cabins: `cabin-A`, `cabin-B`, `cabin-C`

## HTTP API

| Method | Path                  | Description                       |
|--------|-----------------------|-----------------------------------|
| GET    | `/healthz`            | Liveness probe                    |
| POST   | `/tasks`              | Create a dispatch task            |
| GET    | `/tasks`              | List all tasks                    |
| GET    | `/tasks/{id}`         | Fetch a task by id                |
| POST   | `/tasks/{id}/complete`| Mark a task completed             |
| POST   | `/battery`            | Evaluate telemetry for alerts     |

### Create a task

```sh
curl -s localhost:58393/tasks -d '{
  "team":"team-1",
  "cabin":"cabin-A",
  "power_kw":12.5,
  "deadline":"2026-09-01T10:00:00Z"
}' | jq .
```

### Evaluate battery telemetry

```sh
curl -s localhost:58393/battery -d '{
  "voltage":905,"temp":40,"soc":12
}' | jq .
```

## Architecture

```
cmd/server        # main entrypoint: load config, run app, graceful shutdown
internal/app      # wires config + store + httpapi + worker, owns HTTP server
internal/config   # JSON/env/default configuration, port 58393
internal/domain   # Task, BatteryReading, Thresholds + alert evaluation
internal/httpapi  # stdlib-only REST handlers + request-logging middleware (Go 1.22+ routing patterns)
internal/store    # concurrency-safe in-memory store with file snapshots
internal/worker   # overdue scan, dispatch pending, bounded retry of failed
```

The background `Dispatcher` (`internal/app.defaultDispatcher`) is the integration
point for handing tasks to a downstream energy-management system. It succeeds by
default; inject a real implementation to perform the actual dispatch.

## Docker

```sh
docker build -t microgrid-dispatch .
docker run --rm -p 58393:58393 microgrid-dispatch
```

The container builds with `golang:1.26` and runs on a distroless static image,
exposing port **58393**.

## Testing

```sh
go fmt ./...
go mod tidy
go mod verify
go build ./...
go test -timeout=120s -count=1 ./...
```
