# Rollback Runbook - GoNotify v1.0.0

## Scope

Rollback is manual and small-team oriented. It covers binary/config rollback and database restore if cleanup or migration caused unrecoverable issues.

## Immediate service rollback

1. Stop current process.
2. Restore previous binary or checkout previous Git tag/commit.
3. Restore previous `.env` values.
4. Start in server-only mode first:

```bash
GONOTIFY_RUNTIME_MODE=server ./bin/gonotify
```

5. Verify:

```bash
curl http://127.0.0.1:8080/health
curl http://127.0.0.1:8080/ready
```

6. Start worker after server readiness is confirmed.

## Database rollback

Migrations are forward-only in normal operation. If data was removed by cleanup or a schema issue is unrecoverable:

1. Stop server/worker.
2. Restore MySQL backup to a new database using `docs/runbooks/backup-restore.md`.
3. Point `GONOTIFY_MYSQL_DSN` to the restored database.
4. Start with `GONOTIFY_AUTO_MIGRATE=false` for inspection.
5. Verify key routes and data counts.
6. Re-enable normal runtime.

## Cleanup rollback

If cleanup execute removed records unexpectedly:

- Do not continue cleanup.
- Restore from backup to a new database.
- Compare old/new counts.
- Switch DSN only after verification.

## App/key emergency controls

- Disable a compromised app key:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/apps/<app_id>/keys/<key_id>/actions/disable \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}"
```

- Disable an app:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/apps/<app_id>/actions/disable \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}"
```

- Pause delivery without blocking new ingress:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/apps/<app_id>/actions/pause-delivery \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}"
```

## Audit trail

After rollback actions, check:

```bash
curl -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}" \
  'http://127.0.0.1:8080/api/v1/audit-logs?limit=50'
```

## Do not

- Do not edit historical migration files.
- Do not commit `.env` or backups.
- Do not expose app key plaintext after creation/rotation.
