# 发布前验证手册

## 目标

形成一个可追溯的工程结论：

> 这个仓库现在是否适合公开发布？

## 1. 运行自动化门禁

```bash
make verify
```

预期：

- `gofmt` 检查通过
- `go test ./...` 通过
- `go build ./...` 通过
- `go vet ./...` 通过
- 发布相关文档存在性检查通过

## 2. 检查 CI 对齐

查看：

```bash
sed -n '1,200p' .github/workflows/ci.yml
```

预期：

- workflow 调用与本地一致的 gate 入口

## 3. 检查版本与变更记录

```bash
cat VERSION
sed -n '1,200p' CHANGELOG.md
```

预期：

- 版本存在
- 变更记录与当前阶段真实一致

## 4. 检查运行时代表性验证

至少确认：

- 启动失败校验仍然有效
- 鉴权边界仍然有效
- batch create partial-success 语义仍然有效
- dedupe key 重复提交仍然收敛到同一持久任务
- worker pool 并发投递与压力保护仍然可解释
- 至少一个 webhook 投递主链路仍然成功

## 5. 检查对外入口

至少通读：

- `README.md`
- `CONTRIBUTING.md`
- `.github/ISSUE_TEMPLATE/`
- `.github/pull_request_template.md`
- `docs/public/`

目标不是“看过”，而是确认：

- 新读者能理解项目是什么
- 新读者能找到运行与验证入口
- 外部协作者能找到 issue / PR / 协作规则入口
- 公开文档语言统一为中文

## 6. 更新证据文件

把本轮验证结果写入：


## 7. 更新 memory

如仓库当前真相变化，刷新：

- 当前 summary / audit / change
