# internal/provider/anthropic/testdata

本目录存放 `internal/provider/anthropic` 单元测试使用的脱敏 Messages API 协议样本。

## 目录结构

- `ask_standard.sse`：标准 Anthropic Messages 联网回答 SSE 样本（含 `server_tool_use`、`web_search_tool_result`、零宽隐形字符清洗与 `citations_delta`）。
- `ask_pause_turn.sse`：服务端工具循环触发 `pause_turn` 且无结构化引用的单轮截断响应样本。
- `error_not_found.json`：HTTP 404 `not_found_error` 模型未找到错误响应样本。
