# OpenAI 测试夹具 (`internal/provider/openai/testdata`)

存放 OpenAI Responses API 与 Chat Completions API 双协议脱敏 SSE 响应与 HTTP 错误样本，供本包单元测试离线回放。

## 文件索引

- `ask_responses_standard.sse`：Responses API 标准 `web_search` 联网检索、多源 `consulted`、注解替换与用量样本。
- `ask_responses_incomplete.sse`：Responses API `max_output_tokens` 截断（incomplete）响应样本。
- `ask_chat_completions.sse`：Chat Completions API 流式增量 `delta.annotations` 与用量样本。
- `error_auth.json`：HTTP 401 鉴权失败 JSON 错误体样本。
