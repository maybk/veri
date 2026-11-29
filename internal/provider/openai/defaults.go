package openai

import "veri/internal/spec"

const (
	// ProviderName 是 OpenAI 双协议联网回答适配器的唯一标识。
	ProviderName = spec.ProviderOpenAI

	// DefaultBaseURL 是 OpenAI 官方 API 默认基础端点。
	DefaultBaseURL = spec.DefaultOpenAIBaseURL
	// DefaultWireAPI 是默认线协议（官方推荐的 Responses API）。
	DefaultWireAPI = spec.OpenAIWireAPIResponses
	// DefaultAuthHeader 是默认认证请求头模式（Authorization: Bearer）。
	DefaultAuthHeader = spec.OpenAIAuthHeaderAuthorization
	// DefaultWebSearchTool 是 Responses 模式默认服务端联网工具类型。
	DefaultWebSearchTool = spec.OpenAIWebSearchToolDefault
	// DefaultQuickModel 是 Responses 模式下 quick 深度默认模型。
	DefaultQuickModel = "gpt-6-luna"
	// DefaultDeepModel 是 Responses 模式下 deep 深度默认模型。
	DefaultDeepModel = "gpt-6.2-sol"
	// DefaultChatModel 是 Chat Completions 模式未显式配置模型时的默认官方搜索模型。
	DefaultChatModel = "gpt-5-search-api"
	// DefaultDeepEffort 是 Responses 模式 deep 深度的默认推理力度。
	DefaultDeepEffort = spec.OpenAIEffortHigh
	// DefaultAnswerTimeout 是 quick 深度默认总超时时间。
	DefaultAnswerTimeout = spec.DefaultAnswerTimeout
	// DefaultAnswerDeepTimeout 是 deep 深度默认总超时时间。
	DefaultAnswerDeepTimeout = spec.DefaultAnswerDeepTimeout
	// DefaultAnswerConcurrency 是综合回答独立闸门默认最大并发数。
	DefaultAnswerConcurrency = spec.DefaultAnswerConcurrency

	webSearchToolVersioned = "web_search_2025_08_26"
	maxDomainFilters       = 100
)
