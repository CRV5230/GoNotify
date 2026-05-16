# Stage 3 运行手册

## 必需环境变量

- `GONOTIFY_MYSQL_DSN`
- `GONOTIFY_OPERATOR_TOKEN`
- `GONOTIFY_WEBHOOK_INGEST_TOKEN`

## 可选关键变量

- `GONOTIFY_RUNTIME_MODE=all|server|worker`
- `GONOTIFY_ALLOW_PRIVATE_TARGETS=true|false`
- `GONOTIFY_REDIS_ADDR`
- `GONOTIFY_WORKER_CONCURRENCY`
- `GONOTIFY_DISPATCH_GLOBAL_CONCURRENCY`
- `GONOTIFY_DISPATCH_TARGET_CONCURRENCY`
- `GONOTIFY_INGRESS_RATE_LIMIT`
- `GONOTIFY_HOTSPOT_RATE_LIMIT`

## 启动步骤

1. 准备 MySQL
2. 参考 `.env.example` 导出环境变量
3. 执行：

```bash
go run ./cmd/server
```

4. 验证：
   - `GET /health` 返回 `200`
   - `GET /ready` 在数据库就绪后返回 `200`

## webhook 创建鉴权

推荐使用 app key：

- `X-GoNotify-App-Key: <app_key>`
- `Authorization: Bearer <app_key>`

兼容入口仍可使用：

- `X-GoNotify-Ingest-Token: <token>`
- `Authorization: Bearer <token>`

app key 创建、禁用、轮换见：

- `docs/runbooks/v0.7.0-app-api-key-quota-isolation.md`

## Operator 路由鉴权

可使用：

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

## 目标地址安全边界

默认行为：

- 拒绝 `localhost`
- 拒绝环回地址
- 拒绝私网地址
- 拒绝 link-local 地址
- dispatch 阶段会对 DNS 解析结果再次校验

只有本地开发/演示需要回调到本机时，才应显式设置：

```bash
export GONOTIFY_ALLOW_PRIVATE_TARGETS=true
```

## 故障诊断

### 启动后立即退出

先看 stderr / log。

常见原因：

- 缺少 `GONOTIFY_MYSQL_DSN`
- 缺少 `GONOTIFY_OPERATOR_TOKEN`
- 缺少 `GONOTIFY_WEBHOOK_INGEST_TOKEN`
- `GONOTIFY_RUNTIME_MODE` 非法
- duration/int 环境变量格式错误
- `GONOTIFY_RETRY_MAX_INTERVAL < GONOTIFY_RETRY_BASE_INTERVAL`
- `GONOTIFY_STALE_CLAIM_TIMEOUT <= GONOTIFY_DELIVERY_TIMEOUT`

### `/health` 正常但 `/ready` 失败

说明：

- 进程活着
- 但依赖未 ready

优先检查：

1. MySQL 是否可达
2. Redis 是否可达，或是否已退化为本地运行时保护
3. DSN 是否正确

### webhook 创建返回 401

通常意味着：

- app key / ingest token 缺失
- app key / ingest token 错误
- app key 已被禁用

### webhook 创建返回 403

通常意味着：

- app 已被禁用

### webhook 创建返回 400 unsafe target_url

通常意味着：

- 目标地址属于环回/私网/link-local
- 目标域名解析到了受限地址
- URL 本身非法

### 批量创建出现部分 rejected

这是 `v0.6.0` 的预期语义。

优先检查逐项结果中的 `error`：

- `invalid target_url`：单项目标地址非法
- `unsafe target_url`：单项目标地址触发安全策略
- `request rejected by pressure guard`：入口限流或热点保护触发
- `duplicate` 状态：表示命中已有 `dedupe_key`，不是失败

### 投递出现 `pressure_deferred`

说明 worker pool 在当前压力策略下选择延后投递。

优先检查：

- `GONOTIFY_DISPATCH_GLOBAL_CONCURRENCY`
- `GONOTIFY_DISPATCH_TARGET_CONCURRENCY`
- 单一目标 URL 是否形成热点
- Redis 是否可达

### operator 路由返回 401

通常意味着：

- token 缺失
- token 错误
- 误把受保护接口当成公共接口访问
