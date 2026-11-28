# xAI 脱敏测试样本 (`internal/provider/xai/testdata`)

存放 xAI Responses API（`POST /responses`）脱敏后的 SSE 流与错误响应离线测试夹具：

- `ask_web_quick.sse`：`web_search` 快速回答完整流（含推理摘要、`web_search_call.action.sources[]`、中文多字节 rune 索引 `url_citation`、`cost_in_usd_ticks` 与 `server_side_tool_usage_details`）。
- `ask_x_search.sse`：`x_search` 渠道流（含 `custom_tool_call` `x_keyword_search`、`x.com` 来源标记与 `x_posts_fetched`）。
- `ask_incomplete.sse`：`response.incomplete`（`max_output_tokens` 截断态）。
- `ask_failed.sse`：`response.failed`（流内服务端错误）。
- `ask_relay_no_ticks.sse`：透明中转兼容流（无 `cost_in_usd_ticks`、无 `annotations` 仅正文 `[[N]](url)` 及围栏代码块保护）。
- `error_auth.json`：HTTP 401 鉴权错误 JSON。
