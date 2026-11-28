# Anthropic 通用协议适配器 (`internal/provider/anthropic`)

实现基于 Anthropic Messages API（`POST /messages` 流式 SSE）的通用联网综合回答适配器（`core.Answerer`），默认指向官方端点与标准 `web_search` 服务端工具，并支持通过 `base_url`、`auth_header`、`web_search_tool`、`quick_model` / `deep_model` 与 `custom_headers` 接入各类兼容中转端点。

## 目录结构

- `doc.go`：包职责与依赖边界声明。
- `defaults.go`：默认模型、超时、并发、搜索次数上限与 API 版本常量。
- `wire.go`：Messages API 请求、思考预算与服务端搜索工具传输结构体定义。
- `errors.go`：HTTP 错误（含 529 过载与 404 模型提示）及流内错误分类映射。
- `provider.go`：`Options`、`Provider` 构造以及按工具类型动态计算的保守过滤能力矩阵。
- `ask.go`：`Ask` 请求组装、双模式鉴权头选择、`anthropic.max_uses` 校验与流式响应归约。
- `testdata/`：脱敏后的标准与截断/错误协议测试样本目录。

## 验证

```bash
go test -race -cover ./internal/provider/anthropic/...
```
