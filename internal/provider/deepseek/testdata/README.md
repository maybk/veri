# DeepSeek 测试样本 (`internal/provider/deepseek/testdata`)

存放 DeepSeek Search、Fetch 与 Chat Completions 联网回答（Ask）接口契约测试使用的脱敏响应样本。

## 目录结构

- `search_ok.json`：DeepSeek Search API 成功响应脱敏样本（含相关性 `rerank_score`、权威度 `authority` 与长摘要）。
- `search_empty.json`：DeepSeek Search API 空结果脱敏样本（用于验证空结果零计费）。
- `fetch_ok.json`：DeepSeek Fetch API 网页正文提取成功响应脱敏样本。
- `error.json`：DeepSeek OpenAI 兼容错误响应（余额不足 `Insufficient Balance`）脱敏样本。
- `ask_quick.sse`：DeepSeek 联网回答快速模式（关闭思考）真实流式脱敏样本，含 `server_tool_event`、多区间 `annotations`（含带追踪参数 URL）、`server_tool_calls` 与 `usage`。
- `ask_deep.sse`：DeepSeek 深度思考搜索真实流式脱敏样本，含多步 `search`/`open_page`/`find_in_page`、思维链 Token 与工具用量。
- `ask_constraint.sse`：携带域名与时间提示约束块的真实流式脱敏样本（引用符合域名约束、部分仅查阅来源早于时间窗）。
- `ask_refusal.sse`：流式输出部分正文后以 `finish_reason: content_filter` 内容审核拒答的样本。
- `ask_length.sse`：输出触达最大长度以 `finish_reason: length` 截断结束的样本。
- `ask_midstream_error.sse`：HTTP 200 下生成中途出错、末包带 `error` 与 `usage` 且无 `[DONE]` 的样本。
- `ask_truncated_stream.sse`：未下发 `finish_reason` 提前结束的异常流样本。
- `ask_bad_param.json`：HTTP 400 工具参数非法错误响应脱敏样本。

## 维护规范

- **标准 JSON 格式**：所有 `.json` 样本必须为合法的 RFC 8259 JSON，禁止在文件内写入注释；样本来源与用途统一在本 `README.md` 中记录。
- **彻底脱敏**：禁止包含真实 API Key、账户信息或未脱敏会话标识。
