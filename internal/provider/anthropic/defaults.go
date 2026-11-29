package anthropic

import "veri/internal/spec"

const (
	// ProviderName 是 Anthropic Messages 通用协议适配器的唯一标识。
	ProviderName = spec.ProviderAnthropic

	// DefaultBaseURL 是官方 Anthropic Messages API 默认基础端点。
	DefaultBaseURL = spec.DefaultAnthropicBaseURL
	// DefaultAuthHeader 是默认的认证请求头模式（x-api-key）。
	DefaultAuthHeader = spec.AnthropicAuthHeaderAPIKey
	// DefaultWebSearchTool 是默认服务端联网工具类型标识（兼顾广泛兼容且不依赖代码执行）。
	DefaultWebSearchTool = spec.DefaultAnthropicWebSearchTool
	// DefaultQuickModel 是 quick 深度默认模型标识（中转用户按需覆写）。
	DefaultQuickModel = "claude-haiku-5-5"
	// DefaultDeepModel 是 deep 深度默认模型标识（中转用户按需覆写）。
	DefaultDeepModel = "claude-sonnet-5-5"
	// DefaultAnswerTimeout 是 quick 深度默认总超时时间。
	DefaultAnswerTimeout = spec.DefaultAnswerTimeout
	// DefaultAnswerDeepTimeout 是 deep 深度默认总超时时间。
	DefaultAnswerDeepTimeout = spec.DefaultAnswerDeepTimeout
	// DefaultAnswerConcurrency 是联网问答独立闸门默认最大并发数。
	DefaultAnswerConcurrency = spec.DefaultAnswerConcurrency
	// DefaultDeepThinkingBudget 是 deep 深度默认扩展思考 Token 预算。
	DefaultDeepThinkingBudget = spec.DefaultAnthropicDeepThinkingBudget

	headerAnthropicVersion = "anthropic-version"
	defaultAPIVersion      = "2023-06-01"

	defaultDeepEffort     = "high"
	defaultQuickMaxUses   = 3
	defaultDeepMaxUses    = 10
	defaultQuickMaxTokens = 4096
	defaultDeepMaxTokens  = 16384
	minThinkingBudget     = spec.MinAnthropicThinkingBudget
	maxMaxUses            = spec.MaxAnthropicWebSearchUses
	maxDomainFilters      = 100
)
