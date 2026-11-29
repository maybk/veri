# Responses API 协议状态机 (`internal/llmwire/responses`)

实现 OpenAI / xAI 兼容 Responses API 流式 SSE 响应的完整状态机，支持多段 `output_text` 有序合并、注解 Unicode 码点偏移平移、终包权威快照与流内错误隔离停止。

## 目录结构

- `types.go`：Responses API SSE 信封、输出项、文本分片、URL 注解、用量与错误结构体定义。
- `stream.go`：流式事件状态机、多段文本与注解归并以及厂商扩展钩子分发。
- `citations.go`：标准 Responses API `url_citation` 安全角标落位、围栏安全内联链接回退与仅查阅来源合并。
- `consulted_links.go`：将与上游已查阅来源匹配的正文链接纳入引用。

## 验证

```bash
go test -race -cover ./internal/llmwire/responses/...
```
