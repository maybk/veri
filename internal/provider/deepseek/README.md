# DeepSeek 检索、提取与联网问答适配器 (`internal/provider/deepseek`)

对接 DeepSeek Search（`/v1/tools/search`）、Fetch（`/v1/tools/fetch`）与 Chat Completions 联网工具（`/chat/completions` + `deepseek_web_search`），同时实现 `core.Searcher`、`core.Fetcher` 与 `core.Answerer`。

## 目录结构

- `doc.go`：包职责说明。
- `defaults.go`：默认基础端点、超时、并发上限、默认问答模型与推理强度常量。
- `provider.go`：适配器构造、按角色隔离的密钥池与并发闸门初始化及能力声明。
- `wire.go`：检索、网页提取与流式联网问答的 JSON 传输结构定义。
- `search.go`：检索操作符拼装（`site:` / `-site:` / `after:` / `before:`）、128 字符长度预检与结果归一化。
- `fetch.go`：网页提取调用与 `core.Page` 结构映射。
- `prompts.go`：联网问答英文系统提示词与 `latest_reminder` 协议日期语境构造。
- `ask_stream.go`：Chat Completions SSE 事件累积、阶段进度分发与用量提取。
- `ask_citations.go`：按 Unicode 码点区间注入 `[N]` 引用角标与工具来源元数据回填。
- `ask.go`：联网问答流式调用、结束形态映射与错误处理。
- `errors.go`：HTTP 状态码与响应体错误消息到 `core.Code` 的分类映射。
- `testdata/`：脱敏的上游响应测试样本目录。

## 开发规范

- **长度前置校验**：拼装过滤操作符后的检索词超过 128 个 Unicode 字符时，必须在本地直接返回带 `Provider="deepseek"` 的 `invalid_argument` 错误。
- **角色资源隔离**：`Search`/`Fetch` 与 `Ask` 必须各自持有独立的 `keypool.Pool` 与 `httpx.Gate`，防止模型侧限流冻结检索。
- **可选成本计算**：仅在显式配置了 `price_search` / `price_fetch` 且检索结果非空（或提取成功）时生成 `Cost`；联网问答仅报告用量，不硬编码估算金额。

## 验证

```bash
go test -race ./internal/provider/deepseek/...
```
