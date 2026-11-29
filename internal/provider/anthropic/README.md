# Anthropic 通用协议适配器 (`internal/provider/anthropic`)

基于 Anthropic Messages API（`POST /messages` 流式 SSE）的联网问答适配器（`core.Answerer`），支持官方端点与兼容中转。`quick` 默认关闭思考；`deep` 对 Claude 4.6+ 启用自适应思考，旧版及未识别模型沿用 `deep_thinking_budget`。

## 目录结构

- `doc.go`：包职责与依赖边界声明。
- `defaults.go`：默认模型、超时、并发、搜索次数上限与 API 版本常量。
- `wire.go`：Messages API 请求、思考配置与搜索工具传输结构体定义。
- `errors.go`：HTTP 错误（含 529 过载与 404 模型提示）及流内错误分类映射。
- `provider.go`：`Options`、`Provider` 构造以及按工具类型动态计算的保守过滤能力矩阵。
- `ask.go`：`Ask` 请求组装、双模式鉴权头选择、`anthropic.max_uses` 校验与流式响应归约。
- `testdata/`：脱敏后的标准与截断/错误协议测试样本目录。

## 验证

```bash
go test -race -cover ./internal/provider/anthropic/...
```
