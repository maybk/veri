# Anthropic Messages API 协议状态机 (`internal/llmwire/messages`)

实现 Anthropic Messages API 流式 SSE 响应的状态机、块级 `citations_delta` 归并、服务端 `web_search` 结果/错误容错解析、累计用量映射与 `overloaded_error`（HTTP 529）错误分类，兼容官方端点与国内/第三方兼容中转。

## 目录结构

- `types.go`：Messages API SSE 事件、内容块、块级引用、服务端搜索结果与用量结构体定义。
- `stream.go`：内容块驱动的流式状态机、工具调用进度提取（兼容标准与兼容端点输入格式）与累计用量覆写。
- `citations.go`：多文本块连续拼接、块尾去重角标贴附、搜索结果元数据合并与安全 URL 引用归一。
- `errors.go`：HTTP 状态码（含 529 过载）与流内 `event: error` 到统一错误码的分类映射。
- `testdata/`：脱敏后的标准 Claude 与兼容端点 SSE 契约样本目录。

## 验证

```bash
go test -race -cover ./internal/llmwire/messages/...
```
