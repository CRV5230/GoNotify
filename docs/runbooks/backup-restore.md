# Backup / Restore Runbook

## 目标

本手册给出 GoNotify 当前 MySQL 真相库的人工备份与恢复步骤。当前项目不引入新的备份技术栈，使用 MySQL 原生命令完成。

## 备份前检查

1. 确认当前版本与 migration：

```bash
cat VERSION
```

2. 确认服务 ready：

```bash
curl http://127.0.0.1:8080/ready
```

3. 如要执行 cleanup，先运行 dry-run 并记录计数。

## 备份

```bash
mysqldump \
  --single-transaction \
  --routines \
  --triggers \
  --set-gtid-purged=OFF \
  -h <host> -P <port> -u <user> -p \
  gonotify > gonotify-backup-$(date +%Y%m%d%H%M%S).sql
```

建议同时保存：

- `VERSION`
- `CHANGELOG.md`
- 当前 `GONOTIFY_*` 配置摘要（不得保存明文 token）
- backup 文件 checksum

```bash
sha256sum gonotify-backup-*.sql
```

## 恢复到新库

```bash
mysql -h <host> -P <port> -u <user> -p -e 'CREATE DATABASE gonotify_restore CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;'
mysql -h <host> -P <port> -u <user> -p gonotify_restore < gonotify-backup.sql
```

恢复后启动服务前建议：

1. 指向恢复库设置 `GONOTIFY_MYSQL_DSN`；
2. 设置 `GONOTIFY_AUTO_MIGRATE=false` 先检查；
3. 启动 server-only：

```bash
GONOTIFY_RUNTIME_MODE=server go run ./cmd/server
```

4. 验证：

```bash
curl http://127.0.0.1:8080/health
curl http://127.0.0.1:8080/ready
```

5. 抽查：

```bash
curl -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}" \
  http://127.0.0.1:8080/api/v1/apps

curl -H "X-GoNotify-Operator-Token: ${GONOTIFY_OPERATOR_TOKEN}" \
  http://127.0.0.1:8080/api/v1/deliveries
```

## 回滚建议

- schema migration 已通过 `schema_migrations` 记录 checksum，不建议手工修改历史 migration。
- 如 cleanup execute 误删，应停止服务、恢复备份到新库、切换 DSN。
- app key 明文不会出现在备份中；恢复后原 app key 仍可用，因为 hash 保留。

## 安全注意

- 备份文件包含 payload 与 token hash，应按敏感数据管理。
- 不要把备份文件提交到 Git。
- 不要在 issue / PR / release note 中贴出 DSN、operator token、app key 明文。
