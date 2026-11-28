# internal/llmwire/messages/testdata

本目录存放 `internal/llmwire/messages` 协议状态机单元测试使用的脱敏 SSE 样本。

## 目录结构

- `claude_standard.sse`：官方 Claude Messages API 标准流式响应样本（含 `input_json_delta`、`web_search_tool_result`、`citations_delta` 与累计 `usage`）。
- `deepseek_compat_deep.sse`：DeepSeek Anthropic 兼容端点深度思考流式样本（含 `thinking_delta`、多词 `queries` 搜索、连续文本块引用与 `thinking_tokens`）。
- `tool_error_pause_turn.sse`：服务端 `web_search_tool_result_error`（`max_uses_exceeded`）与 `stop_reason=pause_turn` 样本。
- `refusal.sse`：内容安全策略触发 `stop_reason=refusal` 终止样本。
- `overloaded_stream.sse`：HTTP 200 流内返回 `overloaded_error` 且携带部分用量的中断样本。
