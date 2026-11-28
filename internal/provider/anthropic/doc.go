// Package anthropic 实现基于 Anthropic Messages API（POST /messages）的通用协议综合回答适配器（core.Answerer）。
// 支持官方 Claude 端点以及国内/三方 Anthropic 兼容端点（如 DeepSeek /anthropic/v1 及兼容中转），
// 流式状态机、块级引用归一与错误分类全部复用 internal/llmwire/messages。
package anthropic
