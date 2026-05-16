# API Reference - GoNotify v1.0.0

- status: v1.0.0 release candidate
- source checked against: `internal/api/router.go`
- auth headers:
  - webhook app key: `X-GoNotify-App-Key: <app_key>` or `Authorization: Bearer <app_key>`
  - ingest compatibility token: `X-GoNotify-Ingest-Token: <token>`
  - operator token: `X-GoNotify-Operator-Token: <token>` or `Authorization: Bearer <token>`

## Public health/readiness

| Method | Path | Auth | Purpose |
| --- | --- | --- | --- |
| GET | `/health` | none | process liveness |
| GET | `/ready` | none | dependency readiness |

## Webhook ingress

| Method | Path | Auth | Purpose |
| --- | --- | --- | --- |
| POST | `/api/v1/webhooks` | app key or ingest token | create one webhook task |
| POST | `/api/v1/webhooks/batch` | app key or ingest token | create webhook tasks with per-item results |
| GET | `/api/v1/webhooks/:id` | same app key / ingest token / operator token | fetch task by id; non-operator callers are app-scoped |

### Create webhook body

```json
{
  "target_url": "https://example.com/callback",
  "payload": {"order_id": "1001"},
  "max_retries": 3,
  "dedupe_key": "order-1001"
}
```

### Batch create body

```json
{
  "items": [
    {
      "client_id": "order-1001",
      "target_url": "https://example.com/callback",
      "payload": {"order_id": "1001"},
      "max_retries": 3,
      "dedupe_key": "order-1001"
    }
  ]
}
```

Item statuses:

- `created`
- `duplicate`
- `rejected`

## Operator app/key APIs

All routes require operator token.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/v1/apps` | list apps |
| POST | `/api/v1/apps` | create app |
| GET | `/api/v1/apps/:id` | get app |
| POST | `/api/v1/apps/:id/actions/disable` | disable app ingress |
| POST | `/api/v1/apps/:id/actions/enable` | enable app |
| POST | `/api/v1/apps/:id/actions/pause-delivery` | pause delivery claim for app |
| POST | `/api/v1/apps/:id/actions/resume-delivery` | resume delivery claim for app |
| GET | `/api/v1/apps/:id/keys` | list app keys without secret/hash |
| POST | `/api/v1/apps/:id/keys` | create app key and return one-time token |
| POST | `/api/v1/apps/:id/keys/actions/rotate` | atomically create a replacement key and disable old active keys |
| POST | `/api/v1/apps/:id/keys/:key_id/actions/disable` | disable one key |
| GET | `/api/v1/apps/:id/webhooks` | list webhook tasks for app |

## Operator delivery APIs

All routes require operator token.

| Method | Path | Query/body | Purpose |
| --- | --- | --- | --- |
| GET | `/api/v1/deliveries` | `app_id`, `state`, `task_id`, `limit` | list delivery summaries |
| GET | `/api/v1/deliveries/:id` | none | get delivery detail |
| GET | `/api/v1/dead-letters` | `app_id` | list dead-letter deliveries |
| POST | `/api/v1/deliveries/:id/actions/retry` | none | retry a non-processing failed delivery |
| POST | `/api/v1/deliveries/:id/actions/replay` | none | replay delivery with attempt counters reset |
| POST | `/api/v1/deliveries/:id/actions/cancel` | none | cancel delivery as terminal state |
| POST | `/api/v1/dead-letters/actions/replay` | `{"app_id":"optional","limit":50}` | batch replay dead letters |

Batch dead-letter replay response includes per-item status:

```json
{
  "items": [
    {"delivery_id": "delivery_1", "task_id": "task_1", "status": "replayed"},
    {"delivery_id": "delivery_2", "task_id": "task_2", "status": "failed", "error": "reason"}
  ],
  "count": 1,
  "failed": 1
}
```

## Operator cleanup/audit APIs

All routes require operator token.

| Method | Path | Body/query | Purpose |
| --- | --- | --- | --- |
| POST | `/api/v1/admin/cleanup/dry-run` | `{"before":"RFC3339","limit":100}` | count cleanup candidates without deleting |
| POST | `/api/v1/admin/cleanup/execute` | `{"before":"RFC3339","limit":100}` | delete expired terminal records |
| GET | `/api/v1/audit-logs` | `app_id`, `action`, `resource_type`, `limit` | list operator audit logs |
| GET | `/admin/v1/diagnostics/runtime` | none | bounded runtime diagnostics |

## State semantics

- app `active`: app key ingress allowed; deliveries can be claimed.
- app `disabled`: app key ingress rejected.
- app `paused`: app key ingress allowed; delivery claim paused.
- delivery `pending`: claimable if app not paused.
- delivery `processing`: currently claimed.
- delivery `retry_wait`: claimable after `next_attempt_at` if app not paused.
- delivery `succeeded`: terminal.
- delivery `dead_letter`: terminal until replayed.
- delivery `cancelled`: terminal and not claimable.

## Sensitive data rule

- App key plaintext appears only in create/rotate response.
- App key list responses expose `token_prefix`, never plaintext token or hash.
- Runtime diagnostics expose configured/not-configured flags, not token/DSN secrets.
