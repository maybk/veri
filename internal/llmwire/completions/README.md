# Chat Completions 协议状态机 (`internal/llmwire/completions`)

实现 OpenAI 兼容 Chat Completions API 流式 SSE 响应的增量归约、通用引用标准化与钩子扩展，支持推理增量、正文拼接、流式注解与顶层引用归集、终止原因与用量归集及流内错误隔离停止。

## 目录结构

- `types.go`：Chat Completions SSE 分块、选项、增量、用量与流内错误结构体定义。
- `stream.go`：面向 `httpx.DoStream` 的流式事件状态机与厂商扩展钩子分发。
- `citations.go`：Chat Completions `url_citation` 区间归一化及顶层 `citations[]` 重映射。

## 验证

```bash
go test -race -cover ./internal/llmwire/completions/...
```
