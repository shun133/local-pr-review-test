# GitHub Scan 应用服务

## CreateGithubScan

1. 校验输入。
2. 根据凭证调用 GithubClient 检查仓库权限。只有 GitHub 明确返回 `permissions.pull=true` 才能继续。
3. 将 ref 解析为 commit SHA。
4. 根据 ownerId 和 idempotencyKey 查询已有结果。
5. 创建 Scan 和 ScanJob。
6. 在同一事务中保存结果。

### Go 接入

入口为 `application.CreateGithubScan.Execute(ctx, ownerID, input)`。从鉴权上下文传入用户 ID，从 `Idempotency-Key` 请求头填入 `input.IdempotencyKey`。仓库使用 `https://github.com/owner/repo` 形式的 URL，支持末尾的 `.git`。名称为空时使用 `owner/repo`。

- `GitHub` 使用 `infrastructure.GitHub`。调用方提供 `TransportFor`，由身份服务核验 `ownerID` 与 `credentialID` 的归属并返回已认证的 HTTP transport。凭证不可用或不属于该用户时返回 `application.ErrAccessDenied`。
- `Store` 使用 `infrastructure.Postgres{DB: db}`。空库初始化使用 [schema.sql](../../../packages/backend/src/modules/github-scan/infrastructure/schema.sql)。同一用户和幂等键并发写入时，唯一约束决定哪次创建成功，其他请求读取已提交的结果。

重复请求仍需通过权限校验和 ref 解析。普通查询和并发写入冲突都要将已授权的仓库与首次创建时保存的仓库比对。GitHub 所有者和仓库名称均忽略大小写。如果任一名称不同，返回 `idempotency_key_conflict`，不返回扫描信息。

同一仓库重试时返回首次创建的两个 ID、初始状态和原始 SHA，即使分支已更新。创建结果中的 `pending` 仅表示初始状态。

## ExecuteGithubScanJob

1. 原子领取 queued Job。
2. 读取 Scan 和固定 commit。
3. 下载代码。
4. 调用 Scan.start()。
5. 调用扫描引擎。
6. 保存 findings。
7. 调用 Scan.complete() 或 Scan.fail()。
8. 保存 Job 结果。
