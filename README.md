# GitHub Scan Quality Bundle

这是一套用于让模型生成和实现 GitHub Scan 功能的项目资料示例。

## 目标功能

用户提交 GitHub 仓库、ref、凭证和幂等键。系统验证权限，解析固定 commit，创建 Scan 和 ScanJob。Worker 拉取代码，调用扫描引擎，保存 findings，并更新状态。

## Go 实现

[GS-001 创建用例](packages/backend/src/modules/github-scan/application/create.go) 已实现到创建 pending Scan 和 queued ScanJob。调用方负责鉴权，并按[模块说明](docs/modules/github-scan/application.md)注入 GitHub 与 PostgreSQL 适配器。HTTP 路由和 Worker 不在本次实现范围内。

使用 Go 1.24 或更高版本，在仓库根目录运行以下命令。

```bash
go vet ./...
go test -race -v ./...
```

完整验证需要将 `GS_TEST_DATABASE_URL` 设置为独立 PostgreSQL 16 测试库的连接 URL。测试账号需要有创建 schema 的权限。每项数据库测试都会创建和清理独立的 schema。未设置该变量时，Go 会跳过数据库集成和并发测试。GitHub 请求使用模拟响应，无需真实凭证。

## 资料包中的自动化流程

以下 pnpm 命令描述预期工作流，当前仓库尚未提供相应脚本。

1. 先阅读 `docs/project/`，了解项目级约束。
2. 阅读 `docs/modules/github-scan/`，了解模块规则。
3. 复制 `docs/tasks/templates/task-card.md` 创建任务卡。
4. 执行 `pnpm task:context <task-id>` 生成任务上下文。
5. 将生成的上下文交给模型实现。
6. 执行 `pnpm task:validate <task-id>` 运行测试、Gate 和 Review。

## 目录

- `docs/project/` 项目级约束
- `docs/modules/github-scan/` GitHub Scan 模块知识
- `docs/tasks/` 任务卡和任务示例
- `docs/automation/` 自动组装和验证流程
- `prompts/` 给模型使用的生成提示词
- `schemas/` 机器可读的任务、状态和验证配置
