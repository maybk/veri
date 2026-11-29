package xai

import "veri/internal/spec"

const (
	// ProviderName 是 xAI 适配器的唯一标识。
	ProviderName = spec.ProviderXAI

	// DefaultBaseURL 是 xAI Responses API 默认基础端点。
	DefaultBaseURL = spec.DefaultXAIBaseURL
	// DefaultQuickModel 是 quick 深度默认模型。
	DefaultQuickModel = "grok-4.3"
	// DefaultDeepModel 是 deep 深度默认模型。
	DefaultDeepModel = "grok-4.7"
	// DefaultAnswerTimeout 是 quick 深度默认总超时时间。
	DefaultAnswerTimeout = spec.DefaultAnswerTimeout
	// DefaultAnswerDeepTimeout 是 deep 深度默认总超时时间。
	DefaultAnswerDeepTimeout = spec.DefaultAnswerDeepTimeout
	// DefaultAnswerConcurrency 是综合回答默认最大并发数。
	DefaultAnswerConcurrency = spec.DefaultAnswerConcurrency
	// DefaultQuickMaxTurns 是 quick 深度默认最大工具调用轮数。
	DefaultQuickMaxTurns = 2

	defaultQuickEffort = "low"
	toolTypeWebSearch  = "web_search"
	toolTypeXSearch    = "x_search"

	maxDomainFilters = 5
	maxHandleFilters = spec.MaxXAIHandleFilters
	maxMaxTurns      = spec.MaxXAIMaxTurns
)
