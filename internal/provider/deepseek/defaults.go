package deepseek

import "veri/internal/spec"

const (
	// ProviderName 是 DeepSeek 适配器的唯一标识。
	ProviderName = spec.ProviderDeepSeek

	// DefaultBaseURL 是 DeepSeek 官方 API 根地址。
	DefaultBaseURL = spec.DefaultDeepSeekBaseURL
	// DefaultSearchTimeout 是单次检索默认超时时间。
	DefaultSearchTimeout = spec.DefaultProviderSearchTimeout
	// DefaultFetchTimeout 是单次网页抓取默认超时时间（缓存命中约 120ms，冷抓超时后尽快回退）。
	DefaultFetchTimeout = spec.DefaultDeepSeekFetchTimeout
	// DefaultAnswerTimeout 是快速模式联网问答默认总超时时间。
	DefaultAnswerTimeout = spec.DefaultAnswerTimeout
	// DefaultAnswerDeepTimeout 是深度思考模式联网问答默认总超时时间。
	DefaultAnswerDeepTimeout = spec.DefaultAnswerDeepTimeout
	// DefaultConcurrency 是检索与抓取默认最大并发数。
	DefaultConcurrency = spec.DefaultProviderConcurrency
	// DefaultAnswerConcurrency 是联网问答独立闸门默认最大并发数。
	DefaultAnswerConcurrency = spec.DefaultAnswerConcurrency
	// DefaultAnswerModel 是 DeepSeek 联网工具默认模型标识。
	DefaultAnswerModel = "deepseek-flash"
	// DefaultDeepEffort 是深度思考模式默认推理强度。
	DefaultDeepEffort = spec.DeepSeekEffortHigh

	maxQueryRunes     = 128
	maxExcludeSites   = 50
	maxRerankScore    = 3.0
	maxAuthorityScore = 4.0
	maxFetchURLLength = spec.DefaultMaxURLLength
)
