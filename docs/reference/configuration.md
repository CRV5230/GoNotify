# Configuration Reference - GoNotify v1.0.0

- status: v1.0.0 release candidate
- source checked against: `internal/config/config.go` and `.env.example`

## Required variables

| Env | Default | Required | Notes |
| --- | --- | --- | --- |
| `GONOTIFY_MYSQL_DSN` | none | yes | MySQL DSN with `parseTime=true` recommended |
| `GONOTIFY_OPERATOR_TOKEN` | none | yes | protects operator/admin routes |
| `GONOTIFY_WEBHOOK_INGEST_TOKEN` | none | yes | compatibility ingress token; app key is preferred for new clients |

## General runtime

| Env | Default | Notes |
| --- | --- | --- |
| `GONOTIFY_SERVICE_NAME` | `gonotify` | diagnostics/health service name |
| `GONOTIFY_HTTP_ADDR` | `:8080` | listen address |
| `GONOTIFY_VERSION` | `dev` | runtime version string |
| `GONOTIFY_RUNTIME_MODE` | `all` | `all`, `server`, or `worker` |
| `GONOTIFY_AUTO_MIGRATE` | true except worker mode | apply embedded migrations at startup |
| `GONOTIFY_ENSURE_DEFAULT_APP` | true except worker mode | ensure default app exists |
| `GONOTIFY_DEFAULT_APP_ID` | `app-default` | compatibility ingest token app id |
| `GONOTIFY_DEFAULT_APP_NAME` | `Default App` | default app display name |
| `GONOTIFY_MAX_RETRIES` | `10` | upper bound for user-supplied webhook `max_retries` |

## MySQL pool

| Env | Default | Validation |
| --- | --- | --- |
| `GONOTIFY_DB_MAX_OPEN_CONNS` | `10` | `> 0` |
| `GONOTIFY_DB_MAX_IDLE_CONNS` | `10` | `>= 0` and `<= max open` |
| `GONOTIFY_DB_CONN_MAX_LIFETIME` | `5m` | `> 0` |

## HTTP/security

| Env | Default | Validation |
| --- | --- | --- |
| `GONOTIFY_ALLOW_PRIVATE_TARGETS` | `false` | boolean |
| `GONOTIFY_PUBLIC_REQUEST_BODY_LIMIT_BYTES` | `1048576` | `> 0` |
| `GONOTIFY_BATCH_MAX_ITEMS` | `100` | `> 0` |
| `GONOTIFY_SHUTDOWN_TIMEOUT` | `10s` | valid duration |
| `GONOTIFY_READ_TIMEOUT` | `10s` | valid duration |
| `GONOTIFY_WRITE_TIMEOUT` | `10s` | valid duration |
| `GONOTIFY_IDLE_TIMEOUT` | `60s` | valid duration |
| `GONOTIFY_READ_HEADER_TIMEOUT` | `5s` | valid duration |

## Worker/delivery

| Env | Default | Validation |
| --- | --- | --- |
| `GONOTIFY_OUTBOX_POLL_INTERVAL` | `1s` | valid duration |
| `GONOTIFY_OUTBOX_BATCH_SIZE` | `10` | `> 0` |
| `GONOTIFY_WORKER_CONCURRENCY` | `4` | `> 0` |
| `GONOTIFY_DELIVERY_TIMEOUT` | `5s` | `> 0` |
| `GONOTIFY_RETRY_BASE_INTERVAL` | `1s` | `> 0` |
| `GONOTIFY_RETRY_MAX_INTERVAL` | `30s` | `>= retry base` |
| `GONOTIFY_STALE_CLAIM_TIMEOUT` | `30s` | greater than delivery timeout |

## Redis acceleration / pressure controls

| Env | Default | Validation |
| --- | --- | --- |
| `GONOTIFY_REDIS_ADDR` | `127.0.0.1:6379` | non-empty |
| `GONOTIFY_REDIS_PASSWORD` | empty | optional |
| `GONOTIFY_REDIS_DB` | `0` | `>= 0` |
| `GONOTIFY_REDIS_TIMEOUT` | `1s` | `> 0` |
| `GONOTIFY_DISPATCH_GLOBAL_CONCURRENCY` | `32` | `> 0` |
| `GONOTIFY_DISPATCH_TARGET_CONCURRENCY` | `8` | `> 0` |
| `GONOTIFY_INGRESS_RATE_LIMIT` | `0` | `>= 0`; zero disables ingress rate limit |
| `GONOTIFY_HOTSPOT_RATE_LIMIT` | `0` | `>= 0`; zero disables write-side hot-key rate limit |
| `GONOTIFY_PRESSURE_WINDOW` | `1s` | `> 0` |
| `GONOTIFY_DEDUPE_RESERVATION_TTL` | `1m` | `> 0` |

## Safe diagnostics

`GET /admin/v1/diagnostics/runtime` returns safe config summaries only:

- booleans for token/DSN configured state;
- timing and numeric settings;
- Redis address/db;
- no MySQL DSN;
- no operator token;
- no ingest token;
- no app key plaintext/hash.

## Compatibility notes

- Go module baseline is Go `1.25.0` because the dependency graph is pinned to non-vulnerable `golang.org/x/net >= v0.53.0`.
- Migration bootstrap avoids MySQL-version-sensitive `ADD COLUMN IF NOT EXISTS`; it checks `INFORMATION_SCHEMA.COLUMNS` first, then applies a plain `ALTER TABLE` only for legacy migration tables missing `checksum`.
