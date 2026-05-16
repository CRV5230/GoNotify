# 发布检查清单

- 状态：当前有效模板
- 作用：Stage 4/5 仓库发布前核对

## 自动化门禁

- [ ] `make verify` 本地通过
- [ ] GitHub Actions CI 与本地门禁一致

## 运行与边界验证

- [ ] 启动失败路径仍然返回可执行错误
- [ ] webhook ingest 鉴权边界仍然有效
- [ ] batch create 逐项结果语义仍然有效
- [ ] dedupe key 重复提交不会生成重复持久任务
- [ ] operator/admin 鉴权边界仍然有效
- [ ] 默认目标地址安全边界仍然有效
- [ ] 代表性 webhook 投递主链路仍然通过
- [ ] worker pool / 背压 / 热点保护有当前轮证据

## 发布记录

- [ ] `VERSION` 已明确更新/确认
- [ ] `CHANGELOG.md` 已更新
- [ ] `LICENSE` 已存在

## 对外入口

- [ ] README 已与当前仓库状态一致
- [ ] `CONTRIBUTING.md` 已与当前协作规则一致
- [ ] 中文 issue/PR 模板存在且可用
- [ ] FAQ / 项目边界 / 仓库使用说明入口可找到

## 最终结论

- [ ] 当前公开仓库终态审计结论为 APPROVE
- [ ] 当前正式 OSS 发布审计结论为 APPROVE
