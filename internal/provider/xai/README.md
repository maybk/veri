# xAI 适配器 (`internal/provider/xai`)

实现基于 xAI Responses API（`POST /responses` 流式 SSE）的联网综合回答适配器（`core.Answerer`），原生支持 `web_search`（域名白/黑名单）与 `x_search`（X 账号与半开日期过滤），并兼容自定义 `base_url` 与 `custom_headers` 中转端点。

## 目录结构

- `doc.go`：包职责与依赖边界声明。
- `defaults.go`：xAI 默认模型、超时、并发与过滤上限常量。
- `wire.go`：Responses API 请求体与 xAI 专属扩展用量传输结构体定义。
- `errors.go`：HTTP 状态码与流内错误到标准错误码的分类映射。
- `provider.go`：`Options`、`Provider` 构造、请求感知渠道解析（默认 `web,x`）及动态 `AnswerCapabilities`。
- `ask_stream.go`：基于 `llmwire/responses` 挂载 `custom_tool_call` 进度与 `cost_in_usd_ticks` 纯账单解析。
- `ask.go`：`Ask` 请求组装（`store: false`、`max_turns`、`web_search`/`x_search` 工具与选项校验）、来源渠道标注与流式执行。
- `citations.go`：X 帖子 ID 识别、同帖别名匹配与发布时间范围核查。
- `testdata/`：脱敏后的真实 SSE 样本与错误夹具目录。

## 验证

```bash
go test -race ./internal/provider/xai/...
```
