# GitHub 结构化提取器 (`internal/provider/github`)

基于 GitHub REST API 将仓库主页、源码文件（`blob`）、Issue、Pull Request、Discussion、Commit 与 Release 的单条详情及列表页转换为结构化 Markdown，实现 `core.SpecialistFetcher`。

## 目录结构

- `doc.go`：包职责说明。
- `defaults.go`：默认 API / Raw 端点、超时、并发与列表分页上限、列表来源类型及保留顶层路径表。
- `provider.go`：提取器构造、单条与列表 URL 形态识别与路径穿越守卫（`Match`）及可选 `GITHUB_TOKEN` 池注入。
- `wire.go`：README、Issue、Comment、Pull Request、Discussion、Commit、Release 与搜索列表响应结构定义。
- `fetch.go`：按 URL 路由分发对应 REST API 请求与多令牌故障切换。
- `list.go`：Issue、PR、Discussion、Release 与 Commit 列表页 API 拉取与结果组装。
- `list_query.go`：列表查询参数校验、网页版 `?q=` 降级至 `core` 端点、跨仓搜索限定符剥离与 `Link` 分页头解析。
- `list_render.go`：列表页结构化 Markdown 渲染、链接文本防逃逸与翻页提示拼装。
- `render.go`：单条 Issue、PR（含行级代码审查评论）、Discussion 与 Commit 结构化 Markdown 组装。
- `errors.go`：GitHub API 限流、权限、资源关闭与校验错误到 `core.Code` 的映射。
- `testdata/`：脱敏的上游响应测试样本目录。

## 开发规范

- **零密钥可用**：未配置 `GITHUB_TOKEN` 时以匿名模式工作，仅在配置了有效令牌时附加 `Authorization` 头。
- **动态 User-Agent**：统一通过 `spec.UserAgent(version)` 发送版本化标识以满足 GitHub API 要求。

## 验证

```bash
go test -race ./internal/provider/github/...
```
