# GoNotify v1.0.0 Release Notes

## Summary

GoNotify v1.0.0 is the first production-ready release candidate for a small-team webhook delivery service built with Go, Gin, MySQL, Redis, Makefile, GitHub Actions, and Markdown docs.

## Highlights

- Durable MySQL-backed webhook task, outbox, delivery, and attempt state.
- Reliable async delivery with retry, dead-letter, stale-claim recovery, retry/replay controls.
- Batch webhook create with per-item partial-success semantics.
- App / API key isolation with key rotation and app-scoped dedupe/rate limits.
- Redis runtime acceleration for dedupe, ingress/hotspot protection, and worker concurrency gates.
- Delivery cancel, app pause/resume delivery, dead-letter batch replay.
- Operator audit logs and retention cleanup dry-run/execute.
- Repo-native pressure/fault drills and race gate.
- Chinese OSS-ready public docs, runbooks, examples, and collaboration docs.

## Post-candidate hardening included

- Server-only `/ready` no longer panics when the worker runtime is disabled.
- Public release tree excludes internal development, interview, progressive-memory, and agent-governance documents.

## Verification

- `make verify`: PASS
- `make pressure`: PASS
- `make race`: PASS
- `git diff --check`: PASS
- Final audits: APPROVE

## Important boundaries

- Webhook is the only formal runtime channel.
- MySQL is final durable truth.
- Redis is acceleration/protection only.
- No frontend UI, Kafka/RabbitMQ/K8s/Prometheus/Grafana/OpenTelemetry, RBAC, or SSO in this release.

## Recommended first-run docs

- `README.md`
- `docs/reference/api.md`
- `docs/reference/configuration.md`
- `docs/runbooks/deployment.md`
- `docs/runbooks/backup-restore.md`
- `docs/runbooks/rollback.md`
