# GoNotifyX / GoNotify

[![CI Gate](https://img.shields.io/badge/CI-make%20release--gate-brightgreen)](.github/workflows/ci.yml)
[![Release](https://img.shields.io/badge/release-v1.0.0-blue)](docs/release/github-release-notes-v1.0.0.md)
[![License](https://img.shields.io/badge/license-MIT-yellow)](LICENSE)
[![Collaboration](https://img.shields.io/badge/collaboration-CODEOWNERS%20%2B%20CoC-purple)](CODE_OF_CONDUCT.md)

GoNotifyX / GoNotify 是一个以 **Webhook 异步通知投递**、**工程化可验证交付**、**中文公开仓库终态** 为目标的 Go 后端项目。

当前仓库已经完成：

- v0.6.0：产品能力扩展与高并发抗压
- v0.7.0：App / API Key / 配额隔离
- v0.8.0：投递控制与运维闭环
- v0.9.0：上线级抗压与故障演练
- v1.0.0：上线候选与正式收口
- post-v1.0.0 修复：依赖漏洞、SSRF、状态机 CAS、清理事务、Redis/LocalGuard、发布门禁补强
- 2026-05-17 示例补强：新增独立订单履约实际使用案例，并完成 MySQL/Redis live smoke 与轻量压测
- Stage 1：持久化基线
- Stage 2：可靠异步投递
- Stage 3：运行时硬化与可维护性
- Stage 4：质量门禁与发布工程
- Stage 5：中文 OSS 对外仓库终态收口
- 2026-05-15 审计修复：安全边界、fail-fast 配置、恢复语义、LICENSE 收口

当前状态可概括为：

- 代码主链路可运行、可验证；
- 质量门禁、发布前验证闭环已建立；
- webhook 创建入口已支持 app key 主路径，并保留 ingest token 兼容入口；
- 已支持批量写入、去重键、worker pool 并发投递与 Redis 运行时保护；
- 已支持 app 管理、app key 创建/轮换/禁用、app 级任务/投递查询与 app 级限流隔离；
- 已支持 delivery cancel、app pause/resume delivery、dead-letter 批量重放、operator audit log、retention cleanup；
- 已支持 repo-native pressure/fault drills、capacity profile、race gate；
- 对外 README / 协作入口 / issue / PR 模板已统一为中文；
- 仓库当前已达到 v1.0.0 小型团队生产可上线 release candidate 状态，并已追加 post-v1.0.0 审计修复门禁。

---

## 1. 这个项目是什么？

GoNotify 是一个以 **Webhook 通知投递** 为当前主链路的 Go 服务，聚焦：

- 异步任务投递；
- MySQL 持久化；
- 重试 / dead-letter / 恢复语义；
- 运行时可观测与运维边界；
- 逐阶段可验证的工程交付过程。

它既是一个可运行的后端项目，也是一个强调 **治理、记忆、工作流、验证证据** 的仓库化工程样本。

---

## 2. 当前能力边界

### 已实现

- `POST /api/v1/webhooks`
- `POST /api/v1/webhooks/batch`
- `GET /api/v1/webhooks/:id`
- `GET /api/v1/apps`
- `POST /api/v1/apps`
- `GET /api/v1/apps/:id`
- `POST /api/v1/apps/:id/actions/enable`
- `POST /api/v1/apps/:id/actions/disable`
- `POST /api/v1/apps/:id/actions/pause-delivery`
- `POST /api/v1/apps/:id/actions/resume-delivery`
- `GET /api/v1/apps/:id/keys`
- `POST /api/v1/apps/:id/keys`
- `POST /api/v1/apps/:id/keys/actions/rotate`
- `POST /api/v1/apps/:id/keys/:key_id/actions/disable`
- `GET /api/v1/apps/:id/webhooks`
- `GET /health`
- `GET /ready`
- 受保护的 operator/admin 路由
- MySQL 持久化任务与投递状态
- delivery attempt 历史
- retry / dead-letter / stale-claim recovery
- dedupe key / batch partial success
- Redis 运行时加速层：限流、热点保护、基础并发协调
- worker pool 并发投递
- delivery cancel / app pause-resume / dead-letter batch replay
- operator audit log
- retention cleanup dry-run / execute
- pressure/fault drills：batch pressure、duplicate storm、hot target、Redis fault、worker recovery、readiness recovery
- repo-native 质量门禁：`make verify`
- GitHub Actions CI
- release checklist / pre-release runbook / evidence pack

### 当前公开运行边界

- 当前运行时主通道仅为 **webhook**
- webhook 创建推荐使用 app key；`GONOTIFY_WEBHOOK_INGEST_TOKEN` 仅作为兼容入口
- 批量创建允许逐项成功/失败，不默认全有或全无
- `dedupe_key` 按 app 隔离，最终真相在 MySQL，Redis 只做短期加速和削峰
- Redis 入口限流 key 按 app 隔离，避免不同 app 互相误伤
- `cancelled` 是 terminal delivery 状态，不再被 worker claim
- app `paused` 只暂停投递 claim，不等同于禁用 app key
- 默认拒绝私网/环回/link-local 目标地址；仅开发场景可通过 `GONOTIFY_ALLOW_PRIVATE_TARGETS=true` 临时放开
- operator/admin 面需要 `GONOTIFY_OPERATOR_TOKEN`
- 支持 `all` / `server` / `worker` 三种 runtime mode
- 目标是 **可维护、可验证、可公开展示的 OSS 仓库**，不是完整 SaaS 产品

### 当前明确非目标

- 多通道完整运行时平台
- 企业级权限体系
- 外部文档站/官网
- 大规模示例生态
- 社区运营体系

更详细边界请看：

- `docs/public/项目边界与非目标.md`

---

## 3. 快速开始

### 3.1 先读什么

按推荐顺序：

1. `README.md`
2. `docs/reference/api.md`
3. `docs/reference/configuration.md`
4. `docs/runbooks/deployment.md`
5. `docs/runbooks/stage3-runtime-operations.md`

### 3.2 环境变量

复制并修改：

```bash
cp .env.example .env.local
```

关键变量：

- `GONOTIFY_MYSQL_DSN`：MySQL 连接串，必填
- `GONOTIFY_OPERATOR_TOKEN`：operator/admin 保护 token，必填
- `GONOTIFY_WEBHOOK_INGEST_TOKEN`：webhook 创建兼容入口 token，必填
- `GONOTIFY_RUNTIME_MODE`：`all` / `server` / `worker`
- `GONOTIFY_REDIS_ADDR`：Redis 地址，默认 `127.0.0.1:6379`
- `GONOTIFY_WORKER_CONCURRENCY`：worker pool 并发度
- `GONOTIFY_MAX_RETRIES`：用户可设置的 `max_retries` 上限，默认 `10`
- `GONOTIFY_DB_MAX_OPEN_CONNS` / `GONOTIFY_DB_MAX_IDLE_CONNS` / `GONOTIFY_DB_CONN_MAX_LIFETIME`：MySQL 连接池参数

> 当前 `go.mod` 使用 Go `1.25.0`，用于承接非漏洞版本的 `golang.org/x/net` 依赖链。

### 3.3 启动服务

```bash
go run ./cmd/server
```

### 3.4 基础验证

```bash
curl http://127.0.0.1:8080/health
curl http://127.0.0.1:8080/ready
```

### 3.5 质量门禁

```bash
make verify
make pressure
make race
make staticcheck
make security
make release-gate
```

### 3.6 实际使用案例

当前仓库提供一个独立示例：

- `examples/order-fulfillment/`：订单履约系统把订单事件通过 GoNotify 异步投递给下游 receiver。

这个示例不会导入 `internal/`，也不会混入核心运行时；它只通过公开 HTTP API 使用 GoNotify。示例覆盖 app / app key、key rotation、batch partial success、dedupe、retry、pause/resume、audit、cleanup dry-run、Redis guard、MySQL 持久化以及并发写入压测。

快速入口：

```bash
go run ./examples/order-fulfillment/receiver -addr 127.0.0.1:19080

go run ./examples/order-fulfillment/client \
  -mode smoke \
  -base-url http://127.0.0.1:8080 \
  -operator-token "$GONOTIFY_OPERATOR_TOKEN" \
  -callback-url http://127.0.0.1:19080
```

完整说明请看：`examples/order-fulfillment/README.md`。

---

## 4. API 与运行入口

### 公共入口

- `GET /health`
- `GET /ready`
- `POST /api/v1/webhooks`
- `POST /api/v1/webhooks/batch`
- `GET /api/v1/webhooks/:id`

### webhook 创建鉴权

推荐通过 app key 创建 webhook：

- `X-GoNotify-App-Key: <app_key>`
- `Authorization: Bearer <app_key>`

app key 通过 operator API 创建或轮换，明文 token 只会在创建/轮换响应中出现一次。

兼容入口仍支持 ingest token：

- `X-GoNotify-Ingest-Token: <token>`
- `Authorization: Bearer <token>`

兼容入口默认落到 `GONOTIFY_DEFAULT_APP_ID`。新集成应优先使用 app key，以获得 app 级隔离、查询和限流语义。

### 批量创建

`POST /api/v1/webhooks/batch` 接收：

```json
{
  "items": [
    {
      "client_id": "order-1001",
      "target_url": "https://example.com/callback",
      "payload": {"order_id": "1001"},
      "dedupe_key": "order-1001"
    }
  ]
}
```

响应为逐项结果：

- `created`：新任务已创建
- `duplicate`：命中已有 `dedupe_key`
- `rejected`：单项校验、限流或安全策略拒绝

批量语义为**允许批内部分成功**。

### 受保护 operator/admin 入口

需通过以下任一方式提供 operator token：

- `X-GoNotify-Operator-Token: <token>`
- `Authorization: Bearer <token>`

受保护接口：

- `GET /api/v1/apps`
- `POST /api/v1/apps`
- `GET /api/v1/apps/:id`
- `POST /api/v1/apps/:id/actions/enable`
- `POST /api/v1/apps/:id/actions/disable`
- `POST /api/v1/apps/:id/actions/pause-delivery`
- `POST /api/v1/apps/:id/actions/resume-delivery`
- `GET /api/v1/apps/:id/keys`
- `POST /api/v1/apps/:id/keys`
- `POST /api/v1/apps/:id/keys/actions/rotate`
- `POST /api/v1/apps/:id/keys/:key_id/actions/disable`
- `GET /api/v1/apps/:id/webhooks`
- `GET /api/v1/deliveries`
- `GET /api/v1/deliveries/:id`
- `GET /api/v1/dead-letters`
- `POST /api/v1/deliveries/:id/actions/retry`
- `POST /api/v1/deliveries/:id/actions/replay`
- `POST /api/v1/deliveries/:id/actions/cancel`
- `POST /api/v1/dead-letters/actions/replay`
- `POST /api/v1/admin/cleanup/dry-run`
- `POST /api/v1/admin/cleanup/execute`
- `GET /api/v1/audit-logs`
- `GET /admin/v1/diagnostics/runtime`

`GET /api/v1/deliveries` 与 `GET /api/v1/dead-letters` 支持 `app_id` 查询参数。

### app key 示例

创建 app：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/apps \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}" \
  -H 'Content-Type: application/json' \
  -d '{"name":"demo app"}'
```

创建 app key：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/apps/<app_id>/keys \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}" \
  -H 'Content-Type: application/json' \
  -d '{"name":"primary"}'
```

使用 app key 创建 webhook：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/webhooks \
  -H "X-GoNotify-App-Key: <one-time-returned-app-key>" \
  -H 'Content-Type: application/json' \
  -d '{"target_url":"https://example.com/callback","payload":{"order_id":"1001"},"dedupe_key":"order-1001"}'
```

轮换 app key：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/apps/<app_id>/keys/actions/rotate \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}" \
  -H 'Content-Type: application/json' \
  -d '{"name":"rotated"}'
```

轮换会禁用该 app 现有 active key，并返回新的 one-time token。

### 投递控制与运维闭环

取消 delivery：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/deliveries/<delivery_id>/actions/cancel \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}"
```

暂停 / 恢复某个 app 的投递：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/apps/<app_id>/actions/pause-delivery \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}"

curl -X POST http://127.0.0.1:8080/api/v1/apps/<app_id>/actions/resume-delivery \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}"
```

批量重放 dead letters：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/dead-letters/actions/replay \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}" \
  -H 'Content-Type: application/json' \
  -d '{"app_id":"<app_id>","limit":50}'
```

retention cleanup dry-run：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/admin/cleanup/dry-run \
  -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}" \
  -H 'Content-Type: application/json' \
  -d '{"before":"2026-05-01T00:00:00Z","limit":100}'
```

所有 operator 写动作会写入 audit log，可通过 `GET /api/v1/audit-logs` 查询。

---

## 5. 如何验证这个仓库当前是否健康？

### 自动化门禁

```bash
make verify
make pressure
make race
```

当前包含：

- `gofmt` 检查
- `go test ./...`
- `go build ./...`
- `go vet ./...`
- `go test -race ./...`
- repo-native pressure/fault drills via `make pressure`
- `staticcheck`
- `govulncheck`
- `gosec`
- 关键发布文档存在性检查
- `LICENSE` 存在性检查

### CI

- `.github/workflows/ci.yml`

### 发布前验证入口

- `docs/release/release-checklist.md`
- `docs/release/pre-release-runbook.md`
- `CHANGELOG.md`
- `VERSION`

---

## 6. 仓库结构入口

### 对外入口

- `README.md`
- `CONTRIBUTING.md`
- `CODE_OF_CONDUCT.md`
- `.github/CODEOWNERS`
- `.github/ISSUE_TEMPLATE/`
- `.github/pull_request_template.md`
- `docs/public/`
- `docs/release/`

### 工程入口

- `cmd/`
- `internal/`
- `migrations/`
- `tests/`
- `examples/`

---

## 7. 如何参与协作

请先阅读：

- `CONTRIBUTING.md`
- `CODE_OF_CONDUCT.md`

然后使用：

- Bug / 问题反馈：GitHub Issue 模板
- 功能建议：GitHub Issue 模板
- 代码改动：Pull Request 模板

仓库协作设置建议请看：

- `docs/release/github-collaboration-settings-decision.md`

协作前至少执行：

```bash
make verify
```

---

## 8. 常见问题

请看：

- `docs/public/常见问题.md`
- `docs/public/项目边界与非目标.md`
- `docs/public/仓库使用与协作说明.md`

---

## 9. 当前成熟度声明

这个仓库当前已经达到：

- **可运行**
- **可验证**
- **可公开展示**
- **可作为中文 OSS 仓库进行基础协作**
- **具备 app 级写入隔离和运维查询基础**
- **具备基础投递控制、审计记录和 retention cleanup 运维闭环**
- **具备 repo-native 抗压与故障演练基线**

但它仍然不是：

- 完整商业化产品
- 多通道通知平台
- 大规模社区化项目

---

## 10. 许可证

本仓库采用 `MIT License`。

详见：

- `LICENSE`

---

## 11. 进一步阅读

- API 参考：`docs/reference/api.md`
- 配置参考：`docs/reference/configuration.md`
- 部署手册：`docs/runbooks/deployment.md`
- 回滚手册：`docs/runbooks/rollback.md`
- 发布工程入口：`docs/release/README.md`
- 运行手册：`docs/runbooks/stage3-runtime-operations.md`
