# 大模型联网回答线协议层 (`internal/llmwire`)

封装三大主流大模型联网回答标准协议（Chat Completions、Responses、Messages）的共享引用索引、错误分类原语与各协议流式 SSE 状态机，供 `internal/provider/*` 适配器复用。

## 目录结构

- `doc.go`：包职责、零外部 SDK 约定与单向依赖边界说明。
- `errors.go`：通用 HTTP / SSE 错误消息提取、内容安全策略识别与标准错误分类映射。
- `citations.go`：先校验后编号的统一引用索引器、噪声标题清理、围栏安全内联链接改写与统一角标落位原语。
- `prompts.go`：联网综合回答共享英文系统提示词与 UTC 日期反注入护栏构造器。
- `completions/`：Chat Completions API 流式 SSE 状态机、增量归约器与通用引用标准化。
- `responses/`：Responses API 流式 SSE 状态机、多段正文合并与注解码点平移器。
- `messages/`：Anthropic Messages API 流式 SSE 状态机、块级引用归并、工具结果解析与 529 过载错误分类。

## 开发规范

- **零第三方 SDK**：本包及子包仅允许依赖 Go 标准库与本仓基础包（`core` / `httpx` / `mdscan` / `spec` / `textnorm` / `urlnorm`），严禁引入外部依赖或逆向导入业务层。
- **子包解耦**：三个协议子包可依赖根包 `internal/llmwire`，但子包之间严禁相互导入。

## 验证

```bash
go test -race -cover ./internal/llmwire/...
```
