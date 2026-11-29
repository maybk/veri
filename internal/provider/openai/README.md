# OpenAI 双协议联网回答适配器 (`internal/provider/openai`)

实现基于 OpenAI Responses API（`/responses`，默认）与 Chat Completions API（`/chat/completions`）的双协议 `core.Answerer`，默认连接官方 `https://api.openai.com/v1`，并通过 `base_url`、`wire_api`、`auth_header`、`web_search_tool` 与 `custom_headers` 兼容 Azure Foundry / APIM、OpenRouter、LiteLLM、Tinfoil 等第三方 OpenAI 兼容网关。

## 目录结构

- `doc.go`：包职责与协议依赖边界说明。
- `defaults.go`：OpenAI 适配器标识、双协议默认模型与超时/并发边界常量。
- `wire.go`：Responses API 与 Chat Completions API 请求序列化结构。
- `provider.go`：适配器构造、协议与鉴权头校验，以及按协议/工具动态返回原生过滤能力。
- `ask.go`：双协议流式 SSE 联网回答调用、按次扩展参数解析与引用标准化。
- `errors.go`：标准 HTTP 与流内错误分类映射及修复提示。
- `testdata/`：双协议 SSE 响应与错误体测试夹具目录。

## 开发规范

- 仅当 `wire_api = "responses"` 且 `web_search_tool` 为标准 `web_search`（含版本化 `web_search_2025_08_26`）时声明原生域名过滤能力；其余组合保守声明零原生过滤，避免向不兼容端点发送未知字段。
- Chat Completions 对标准搜索使用 `web_search_options`，对显式配置的兼容服务端工具使用 `tools`。
- `web_search_tool = "none"` 显式关闭工具字段注入，以兼容自带联网搜索的三方模型或中转端点。
- 复用 `internal/llmwire/responses`、`internal/llmwire/completions` 与 `internal/httpx.Client.DoStream`，禁止跨 Provider 导入。

## 验证

```bash
go test -race -cover ./internal/provider/openai/...
```
