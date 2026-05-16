# Order Fulfillment Example

这是一个独立于 GoNotify 核心代码的实际使用案例，模拟“电商订单履约系统”把订单事件异步投递给下游履约服务。

## 为什么放在 `examples/`

- 不导入 `internal/` 包。
- 不参与核心运行时。
- 只通过公开 HTTP API 接入 GoNotify。
- 可以作为部署后 smoke / demo / 压测入口。

## 体现的 GoNotify 能力

| 能力 | 示例覆盖方式 |
| --- | --- |
| app / app key 隔离 | client 创建独立 app 与 app key |
| app key 创建与轮换 | smoke 创建 key，随后 rotate，并验证旧 key 失效 |
| webhook 单条写入 | flaky / pause-resume / rotated-key task |
| webhook batch 写入 | batch 同时包含 created / duplicate / rejected |
| dedupe key | batch 内重复订单使用相同 dedupe key |
| batch partial success | 缺失 payload 的 item 被 rejected，不影响其他 item |
| worker 异步投递 | receiver 接收 GoNotify worker 的 HTTP 回调 |
| retry | `/webhooks/flaky` 第一次返回 503，后续成功 |
| app pause/resume delivery | pause 后创建任务，短时间保持 pending；resume 后投递成功 |
| MySQL durable truth | 运行时通过 GoNotify 查询与 live smoke SQL 验证 |
| Redis pressure guard | diagnostics 校验 `pressure_guard.kind=redis` |
| operator audit log | 查询 `GET /api/v1/audit-logs` |
| cleanup dry-run | 调用 retention cleanup dry-run，不删除示例数据 |
| 压测 | pressure 模式并发创建 webhook task |

## 目录结构

```text
examples/order-fulfillment/
├── README.md
├── receiver/
│   └── main.go   # 下游履约系统模拟器
└── client/
    └── main.go   # GoNotify API 使用方与压测入口
```

## 启动 receiver

```bash
go run ./examples/order-fulfillment/receiver \
  -addr 127.0.0.1:19080 \
  -log /tmp/gonotify-order-events.jsonl
```

Receiver 暴露：

- `GET /health`
- `POST /webhooks/success`：返回 `204`
- `POST /webhooks/flaky`：同一 task 第一次返回 `503`，之后返回 `204`
- `POST /webhooks/dead-letter`：一直返回 `503`
- `GET /events`：查看已收到的回调

> 如果 GoNotify 默认拒绝私网 target，演示本地 receiver 时需要设置 `GONOTIFY_ALLOW_PRIVATE_TARGETS=true`。生产环境不要随意放开该选项。

## 运行 smoke

要求 GoNotify 已启动，并设置了 operator token：

```bash
export GONOTIFY_OPERATOR_TOKEN='your-operator-token'

go run ./examples/order-fulfillment/client \
  -mode smoke \
  -base-url http://127.0.0.1:8080 \
  -operator-token "$GONOTIFY_OPERATOR_TOKEN" \
  -callback-url http://127.0.0.1:19080
```

成功时会输出 JSON 摘要，例如：

```json
{
  "pressure_guard_kind": "redis",
  "batch_status_counts": {"created": 2, "duplicate": 1, "rejected": 1},
  "flaky_attempts": 2,
  "pause_observed_state": "pending",
  "old_key_rejected": true
}
```

## 运行压测

```bash
go run ./examples/order-fulfillment/client \
  -mode pressure \
  -base-url http://127.0.0.1:8080 \
  -operator-token "$GONOTIFY_OPERATOR_TOKEN" \
  -callback-url http://127.0.0.1:19080 \
  -requests 100 \
  -concurrency 16
```

压测输出包含：

- 请求数；
- 并发度；
- HTTP 状态统计；
- task 初始状态统计；
- 样例 task id；
- 总耗时。

## 完整演示建议

1. 启动 MySQL / Redis。
2. 启动 GoNotify：

```bash
export GONOTIFY_MYSQL_DSN='user:pass@tcp(127.0.0.1:3306)/gonotify?parseTime=true'
export GONOTIFY_OPERATOR_TOKEN='operator-demo'
export GONOTIFY_WEBHOOK_INGEST_TOKEN='ingest-demo'
export GONOTIFY_RUNTIME_MODE='all'
export GONOTIFY_ALLOW_PRIVATE_TARGETS='true'
export GONOTIFY_REDIS_ADDR='127.0.0.1:6379'
go run ./cmd/server
```

3. 启动 receiver。
4. 运行 smoke。
5. 运行 pressure。
6. 查看 receiver events：

```bash
curl http://127.0.0.1:19080/events | jq
```

## 本轮实测证据

本示例已在本地真实 GoNotify + MySQL + Redis 环境完成部署接入、smoke 与轻量压测。

```text
MySQL=9.6.0
Redis=7.2.5
pressure_guard=redis
smoke_listed_app_tasks=5
flaky_attempts=2
old_rotated_key_rejected=true
pressure_http_201=80
pressure_errors=0
db_counts(tasks/outbox/deliveries/attempts/audits)=85/85/85/6/8
redis_key_count=174
```


## 设计边界

- 示例是“使用方代码”，不是 GoNotify 产品代码。
- 示例不创建新技术栈；只使用 Go 标准库。
- 示例面向本地演示、部署验证、面试讲解和轻量压测，不替代正式压测平台。
