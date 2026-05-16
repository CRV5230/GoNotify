# 变更记录

## 1.0.0 - 2026-05-16

### 发布

- 首个小型团队生产可上线 release candidate。
- 最终 API 文档、配置文档、部署手册、备份恢复手册、回滚手册收口。
- 最终安全审计、迁移审计、运维审计、压力证据审计、full-repo code review、上线审计全部记录。
- GitHub release notes 与 v1.0.0 release evidence 生成。

### 验证

- `make verify` PASS。
- `make pressure` PASS。
- `make race` PASS。
- `git diff --check` PASS。

## 0.9.0 - 2026-05-16

### 新增

- Repo-native pressure/fault drill package：`tests/pressure`。
- `make pressure`：运行 batch pressure、duplicate storm、hot target、Redis fault、worker recovery、readiness drill 与 benchmark。
- `make race`：正式 race gate 覆盖 worker / pressure / service / repository。
- CI `make ci` 纳入 race gate。
- Capacity profile 文档与 v0.9 pressure evidence。

### 强化

- duplicate storm 验证不会生成重复持久 task。
- Redis 不可用或状态丢失时，MySQL durable truth 仍保持正确。
- worker stale claim recovery 与 readiness failure/recovery 纳入可重复测试。

## 0.8.0 - 2026-05-16

### 新增

- Delivery cancel：新增 `cancelled` terminal state。
- App pause / resume delivery：暂停期间该 app 的 pending / retry-wait delivery 不被 worker claim。
- Dead-letter 批量重放 API：`POST /api/v1/dead-letters/actions/replay`。
- Operator audit log：记录 app/key/delivery/cleanup 等 operator 写动作。
- Retention cleanup dry-run / execute：支持清理过期 terminal records。
- Backup / restore 运维手册。

### 强化

- Worker claim 路径显式排除 paused app。
- Operator API 增加取消、暂停、恢复、批量重放、cleanup、audit 查询闭环。
- 状态机补充 cancelled / paused / replayed / cleaned 语义与测试。

## 0.7.0 - 2026-05-16

### 新增

- App 管理能力：创建、查询、启用、禁用。
- App Key 模型与 operator API：创建、列表、禁用、轮换。
- Webhook 创建支持 `X-GoNotify-App-Key` / `Authorization: Bearer <app_key>`。
- Operator API 支持按 app 查询 webhook tasks、deliveries、dead letters。

### 强化

- `GONOTIFY_WEBHOOK_INGEST_TOKEN` 保留为兼容入口，新路径以 app key 为主。
- `dedupe_key` 按 app 隔离，同一 key 在不同 app 下互不冲突。
- Redis / 本地压力保护入口限流 key 按 app 隔离。
- App key 明文只在创建/轮换响应中出现一次，列表接口不返回 token/hash。

## 0.6.0 - 2026-05-16

### 新增

- 批量 webhook 创建入口：`POST /api/v1/webhooks/batch`
- 批量写入逐项结果语义，允许批内部分成功
- webhook task 去重键 `dedupe_key`
- MySQL 持久化去重真相与 Redis 运行时去重加速
- worker pool 并发投递
- Redis-backed 背压 / 限流 / 热点保护 / 基础并发协调

### 强化

- MySQL 仍作为最终持久真相，Redis 只作为运行时加速层
- 投递压力场景下增加可解释的 `pressure_deferred` failure class
- 配置与 `.env.example` 增加 Redis / 并发 / 背压参数

## 0.5.0 - 2026-05-15

### 新增

- Stage 5 中文 OSS 对外仓库终态收口
- 中文 README 首页重构
- 中文 CONTRIBUTING
- 中文 issue / PR 模板
- 中文 FAQ / 项目边界 / 仓库使用说明

### 已具备的工程基础

- Stage 1：持久化基线
- Stage 2：可靠异步投递
- Stage 3：运行时硬化与可维护性
- Stage 4：质量门禁与发布工程
