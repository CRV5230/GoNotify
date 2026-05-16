# Deployment Runbook - GoNotify v1.0.0

## Scope

This runbook describes a small-team deployment using the current stack only:

- Go binary
- MySQL
- Redis
- environment variables
- system/process manager chosen by operator

No Kubernetes, message queue, or external observability stack is required by this project.

## Pre-deploy checklist

```bash
git status --short
cat VERSION
make verify
make pressure
make race
```

Required files:

- `.env.example`
- `docs/reference/api.md`
- `docs/reference/configuration.md`
- `docs/runbooks/backup-restore.md`
- `docs/runbooks/rollback.md`

## Database

1. Create MySQL database.
2. Configure DSN with `parseTime=true`.
3. Keep `GONOTIFY_AUTO_MIGRATE=true` for first startup, or run a controlled startup in `server` mode.
4. Confirm `/ready` returns `200`.

## Redis

Redis is an acceleration/protection layer only. If Redis is unavailable, the service falls back/degrades without changing MySQL durable truth.

Configure:

```bash
GONOTIFY_REDIS_ADDR='127.0.0.1:6379'
GONOTIFY_REDIS_DB='0'
GONOTIFY_REDIS_TIMEOUT='1s'
```

## Build

```bash
go build -o bin/gonotify ./cmd/server
```

## Required env

```bash
export GONOTIFY_MYSQL_DSN='user:pass@tcp(host:3306)/gonotify?parseTime=true'
export GONOTIFY_OPERATOR_TOKEN='<strong-operator-token>'
export GONOTIFY_WEBHOOK_INGEST_TOKEN='<compat-ingest-token>'
export GONOTIFY_RUNTIME_MODE='all'
export GONOTIFY_VERSION='1.0.0'
```

For split deployment:

- API process: `GONOTIFY_RUNTIME_MODE=server`
- Worker process: `GONOTIFY_RUNTIME_MODE=worker`

## Start

```bash
./bin/gonotify
```

## Smoke test

```bash
curl http://127.0.0.1:8080/health
curl http://127.0.0.1:8080/ready
```

Create app/key:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/apps \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}" \
  -H 'Content-Type: application/json' \
  -d '{"name":"production app"}'
```

Create webhook with app key returned by key API:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/webhooks \
  -H "X-GoNotify-App-Key: <app_key>" \
  -H 'Content-Type: application/json' \
  -d '{"target_url":"https://example.com/callback","payload":{"smoke":true},"dedupe_key":"deploy-smoke-1"}'
```

## Post-deploy checks

- `GET /ready` is `200`.
- operator routes require token.
- app key route does not expose token/hash in list response.
- worker claims pending deliveries when app is active.
- audit logs record operator writes.

## Rollback

Use `docs/runbooks/rollback.md`.
