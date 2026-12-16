# GitHub Scan 错误

| 错误码 | 含义 | 可重试 |
|---|---|---|
| invalid_input | 用户、仓库 URL、ref、凭证引用或幂等键无效 | 否 |
| scan_persistence_failed | 查询或事务写入失败 | 使用原幂等键重试 |
| idempotency_key_conflict | 同一用户的幂等键已绑定其他仓库 | 为新仓库使用新键 |
| repository_access_denied | GitHub 未明确授予仓库读取权限 | 否 |
| repository_not_found | 仓库不存在 | 否 |
| commit_not_found | ref 无法解析 | 否 |
| github_rate_limited | GitHub 限流 | 是 |
| github_unavailable | GitHub 暂时不可用 | 是 |
| code_download_failed | 代码下载失败 | 是 |
| engine_timeout | 扫描引擎超时 | 是 |
| engine_failed | 扫描引擎失败 | 依策略 |
| job_already_claimed | Job 已被其他 Worker 领取 | 否 |
