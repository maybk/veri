// Package openai 实现基于 OpenAI Responses API 与 Chat Completions API 的双协议联网综合回答适配器（core.Answerer）。
// 默认对接官方 https://api.openai.com/v1，并支持通过 base_url、wire_api、auth_header、web_search_tool 与 custom_headers
// 无缝适配 Azure OpenAI / APIM、OpenRouter、LiteLLM、Tinfoil 等第三方兼容网关。
// 本包仅依赖 internal/llmwire、internal/llmwire/responses、internal/llmwire/completions 与基础设施包，严禁跨 Provider 导入。
package openai
