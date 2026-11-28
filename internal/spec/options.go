package spec

import "strings"

// 跨包共享的厂商运行模式枚举常量。
const (
	ExaTypeLite          = "lite"
	ExaTypeAuto          = "auto"
	ExaTypeFast          = "fast"
	ExaTypeInstant       = "instant"
	ExaTypeDeepLite      = "deep-lite"
	ExaTypeDeep          = "deep"
	ExaTypeDeepReasoning = "deep-reasoning"

	WSAEditionLite     = "lite"
	WSAEditionStandard = "standard"
	WSAEditionFlagship = "flagship"

	TavilyDepthUltraFast = "ultra-fast"
	TavilyDepthFast      = "fast"
	TavilyDepthBasic     = "basic"
	TavilyDepthAdvanced  = "advanced"

	BraveModeAuto    = "auto"
	BraveModeContext = "context"
	BraveModeWeb     = "web"

	KeenableModePro      = "pro"
	KeenableModeRealtime = "realtime"

	ZhihuSearchDBAll      = "all"
	ZhihuSearchDBRealtime = "realtime"
	ZhihuSearchDBStatic   = "static"

	LinkupDepthFlash        = "flash"
	LinkupDepthFast         = "fast"
	LinkupDepthStandard     = "standard"
	LinkupDepthDeep         = "deep"
	LinkupFetchModeStandard = "standard"
	LinkupFetchModePro      = "pro"

	ParallelModeTurbo    = "turbo"
	ParallelModeFast     = "fast"
	ParallelModeBasic    = "basic"
	ParallelModeAdvanced = "advanced"

	FirecrawlProxyAuto     = "auto"
	FirecrawlProxyBasic    = "basic"
	FirecrawlProxyEnhanced = "enhanced"

	DeepSeekEffortLow  = "low"
	DeepSeekEffortHigh = "high"
	DeepSeekEffortMax  = "max"

	XAISourceWeb = "web"
	XAISourceX   = "x"

	OpenAIWireAPIResponses       = "responses"
	OpenAIWireAPIChatCompletions = "chat_completions"

	OpenAIAuthHeaderAuthorization = "authorization"
	OpenAIAuthHeaderAPIKey        = "api-key"
	OpenAIAuthHeaderXAPIKey       = "x-api-key"

	OpenAIWebSearchToolDefault = "web_search"
	OpenAIWebSearchToolPreview = "web_search_preview"
	OpenAIWebSearchToolNone    = "none"

	OpenAIEffortNone   = "none"
	OpenAIEffortLow    = "low"
	OpenAIEffortMedium = "medium"
	OpenAIEffortHigh   = "high"

	OpenAISearchContextLow    = "low"
	OpenAISearchContextMedium = "medium"
	OpenAISearchContextHigh   = "high"

	AnthropicAuthHeaderAPIKey        = "x-api-key"
	AnthropicAuthHeaderAuthorization = "authorization"
)

// 跨包共享的按次扩展参数键名与兼容别名常量。
const (
	OptExaSearchType          = "exa.search_type"
	OptExaTypeAlias           = "exa_type"
	OptExaCategory            = "exa.category"
	OptExaCategoryAlias       = "exa_category"
	OptTavilySearchDepth      = "tavily.search_depth"
	OptTavilyDepthAlias       = "tavily_depth"
	OptTavilyTopic            = "tavily.topic"
	OptTavilyTopicAlias       = "tavily_topic"
	OptBraveMode              = "brave.mode"
	OptBraveModeAlias         = "brave_mode"
	OptBraveThreshold         = "brave.threshold"
	OptBraveThresholdAlias    = "brave_threshold"
	OptBraveGoggles           = "brave.goggles"
	OptBraveGogglesAlias      = "brave_goggles"
	OptTinyFishDomainType     = "tinyfish.domain_type"
	OptTinyFishDomainAlias    = "tinyfish_domain_type"
	OptWSAIndustry            = "tencent_wsa.industry"
	OptWSAIndustryAlias       = "wsa_industry"
	OptWSAMode                = "tencent_wsa.mode"
	OptWSAModeAlias           = "wsa_mode"
	OptKeenableMode           = "keenable.mode"
	OptKeenableModeAlias      = "keenable_mode"
	OptZhihuWebSearchDB       = "zhihu_web.search_db"
	OptZhihuWebSearchDBAlias  = "zhihu_web_search_db"
	OptZhihuSort              = "zhihu.sort"
	OptZhihuSortAlias         = "zhihu_sort"
	OptLinkupDepth            = "linkup.depth"
	OptLinkupDepthAlias       = "linkup_depth"
	OptParallelMode           = "parallel.mode"
	OptParallelModeAlias      = "parallel_mode"
	OptParallelLocation       = "parallel.location"
	OptParallelLocationAlias  = "parallel_location"
	OptFirecrawlCategory      = "firecrawl.category"
	OptFirecrawlCategoryAlias = "firecrawl_category"

	OptFetchFresh             = "fresh"
	OptTavilyExtractDepth     = "tavily.extract_depth"
	OptTavilyExtractAlias     = "tavily_extract_depth"
	OptTinyFishTTL            = "tinyfish.ttl"
	OptTinyFishTTLAlias       = "tinyfish_ttl"
	OptExaMaxAgeHours         = "exa.max_age_hours"
	OptExaMaxAgeAlias         = "exa_max_age_hours"
	OptLinkupFetchMode        = "linkup.fetch_mode"
	OptLinkupFetchModeAlias   = "linkup_fetch_mode"
	OptLinkupRenderJS         = "linkup.render_js"
	OptLinkupRenderJSAlias    = "linkup_render_js"
	OptFirecrawlProxy         = "firecrawl.proxy"
	OptFirecrawlProxyAlias    = "firecrawl_proxy"
	OptFirecrawlMaxPages      = "firecrawl.max_pages"
	OptFirecrawlMaxPagesAlias = "firecrawl_max_pages"

	OptDeepSeekEffort      = "deepseek.effort"
	OptDeepSeekEffortAlias = "deepseek_effort"

	OptXAISources             = "xai.sources"
	OptXAISourcesAlias        = "xai_sources"
	OptXAIHandles             = "xai.handles"
	OptXAIHandlesAlias        = "xai_handles"
	OptXAIExcludeHandles      = "xai.exclude_handles"
	OptXAIExcludeHandlesAlias = "xai_exclude_handles"
	OptXAIMaxTurns            = "xai.max_turns"
	OptXAIMaxTurnsAlias       = "xai_max_turns"

	OptOpenAIEffort             = "openai.effort"
	OptOpenAIEffortAlias        = "openai_effort"
	OptOpenAISearchContext      = "openai.search_context_size"
	OptOpenAISearchContextAlias = "openai_search_context_size"

	OptAnthropicMaxUses      = "anthropic.max_uses"
	OptAnthropicMaxUsesAlias = "anthropic_max_uses"
)

// ParseBoolOption 解析布尔扩展参数字符串（支持 1/true/yes/on 与 0/false/no/off，大小写不敏感）。
func ParseBoolOption(raw string) (val, ok bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

// NormalizeOptions 返回键已小写去空白、值已去空白的扩展参数副本（无有效项时返回 nil）。
func NormalizeOptions(raw map[string]string) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]string
	for k, v := range raw {
		nk := strings.ToLower(strings.TrimSpace(k))
		if nk == "" {
			continue
		}
		if out == nil {
			out = make(map[string]string, len(raw))
		}
		out[nk] = strings.TrimSpace(v)
	}
	return out
}

// LookupOption 按大小写与前后空白不敏感方式查找首个非空扩展参数值（常规小写键走 O(1) 零分配快路径）。
func LookupOption(opts map[string]string, keys ...string) string {
	if len(opts) == 0 || len(keys) == 0 {
		return ""
	}
	for _, want := range keys {
		if v := strings.TrimSpace(opts[want]); v != "" {
			return v
		}
	}
	for _, want := range keys {
		for k, v := range opts {
			if strings.EqualFold(strings.TrimSpace(k), want) {
				if tv := strings.TrimSpace(v); tv != "" {
					return tv
				}
			}
		}
	}
	return ""
}

// OptionOwner 描述厂商专属扩展参数的归属 Provider 与适用角色。
type OptionOwner struct {
	Provider string
	Role     Role
}

// optionOwners 集中维护全部厂商专属扩展参数（含兼容别名）的归属与角色，供路由自动定向与校验共享。
// 通用参数（如 fresh）不列入此表。
var optionOwners = map[string]OptionOwner{
	// 检索扩展参数
	OptExaSearchType:          {Provider: ProviderExa, Role: RoleSearch},
	OptExaTypeAlias:           {Provider: ProviderExa, Role: RoleSearch},
	OptExaCategory:            {Provider: ProviderExa, Role: RoleSearch},
	OptExaCategoryAlias:       {Provider: ProviderExa, Role: RoleSearch},
	OptTavilySearchDepth:      {Provider: ProviderTavily, Role: RoleSearch},
	OptTavilyDepthAlias:       {Provider: ProviderTavily, Role: RoleSearch},
	OptTavilyTopic:            {Provider: ProviderTavily, Role: RoleSearch},
	OptTavilyTopicAlias:       {Provider: ProviderTavily, Role: RoleSearch},
	OptBraveMode:              {Provider: ProviderBrave, Role: RoleSearch},
	OptBraveModeAlias:         {Provider: ProviderBrave, Role: RoleSearch},
	OptBraveThreshold:         {Provider: ProviderBrave, Role: RoleSearch},
	OptBraveThresholdAlias:    {Provider: ProviderBrave, Role: RoleSearch},
	OptBraveGoggles:           {Provider: ProviderBrave, Role: RoleSearch},
	OptBraveGogglesAlias:      {Provider: ProviderBrave, Role: RoleSearch},
	OptTinyFishDomainType:     {Provider: ProviderTinyFish, Role: RoleSearch},
	OptTinyFishDomainAlias:    {Provider: ProviderTinyFish, Role: RoleSearch},
	OptWSAIndustry:            {Provider: ProviderTencentWSA, Role: RoleSearch},
	OptWSAIndustryAlias:       {Provider: ProviderTencentWSA, Role: RoleSearch},
	OptWSAMode:                {Provider: ProviderTencentWSA, Role: RoleSearch},
	OptWSAModeAlias:           {Provider: ProviderTencentWSA, Role: RoleSearch},
	OptKeenableMode:           {Provider: ProviderKeenable, Role: RoleSearch},
	OptKeenableModeAlias:      {Provider: ProviderKeenable, Role: RoleSearch},
	OptZhihuWebSearchDB:       {Provider: ProviderZhihuWeb, Role: RoleSearch},
	OptZhihuWebSearchDBAlias:  {Provider: ProviderZhihuWeb, Role: RoleSearch},
	OptZhihuSort:              {Provider: ProviderZhihu, Role: RoleSearch},
	OptZhihuSortAlias:         {Provider: ProviderZhihu, Role: RoleSearch},
	OptLinkupDepth:            {Provider: ProviderLinkup, Role: RoleSearch},
	OptLinkupDepthAlias:       {Provider: ProviderLinkup, Role: RoleSearch},
	OptParallelMode:           {Provider: ProviderParallel, Role: RoleSearch},
	OptParallelModeAlias:      {Provider: ProviderParallel, Role: RoleSearch},
	OptParallelLocation:       {Provider: ProviderParallel, Role: RoleSearch},
	OptParallelLocationAlias:  {Provider: ProviderParallel, Role: RoleSearch},
	OptFirecrawlCategory:      {Provider: ProviderFirecrawl, Role: RoleSearch},
	OptFirecrawlCategoryAlias: {Provider: ProviderFirecrawl, Role: RoleSearch},

	// 提取扩展参数
	OptTavilyExtractDepth:     {Provider: ProviderTavily, Role: RoleFetch},
	OptTavilyExtractAlias:     {Provider: ProviderTavily, Role: RoleFetch},
	OptTinyFishTTL:            {Provider: ProviderTinyFish, Role: RoleFetch},
	OptTinyFishTTLAlias:       {Provider: ProviderTinyFish, Role: RoleFetch},
	OptExaMaxAgeHours:         {Provider: ProviderExa, Role: RoleFetch},
	OptExaMaxAgeAlias:         {Provider: ProviderExa, Role: RoleFetch},
	OptLinkupFetchMode:        {Provider: ProviderLinkup, Role: RoleFetch},
	OptLinkupFetchModeAlias:   {Provider: ProviderLinkup, Role: RoleFetch},
	OptLinkupRenderJS:         {Provider: ProviderLinkup, Role: RoleFetch},
	OptLinkupRenderJSAlias:    {Provider: ProviderLinkup, Role: RoleFetch},
	OptFirecrawlProxy:         {Provider: ProviderFirecrawl, Role: RoleFetch},
	OptFirecrawlProxyAlias:    {Provider: ProviderFirecrawl, Role: RoleFetch},
	OptFirecrawlMaxPages:      {Provider: ProviderFirecrawl, Role: RoleFetch},
	OptFirecrawlMaxPagesAlias: {Provider: ProviderFirecrawl, Role: RoleFetch},

	// 回答扩展参数
	OptDeepSeekEffort:           {Provider: ProviderDeepSeek, Role: RoleAsk},
	OptDeepSeekEffortAlias:      {Provider: ProviderDeepSeek, Role: RoleAsk},
	OptXAISources:               {Provider: ProviderXAI, Role: RoleAsk},
	OptXAISourcesAlias:          {Provider: ProviderXAI, Role: RoleAsk},
	OptXAIHandles:               {Provider: ProviderXAI, Role: RoleAsk},
	OptXAIHandlesAlias:          {Provider: ProviderXAI, Role: RoleAsk},
	OptXAIExcludeHandles:        {Provider: ProviderXAI, Role: RoleAsk},
	OptXAIExcludeHandlesAlias:   {Provider: ProviderXAI, Role: RoleAsk},
	OptXAIMaxTurns:              {Provider: ProviderXAI, Role: RoleAsk},
	OptXAIMaxTurnsAlias:         {Provider: ProviderXAI, Role: RoleAsk},
	OptOpenAIEffort:             {Provider: ProviderOpenAI, Role: RoleAsk},
	OptOpenAIEffortAlias:        {Provider: ProviderOpenAI, Role: RoleAsk},
	OptOpenAISearchContext:      {Provider: ProviderOpenAI, Role: RoleAsk},
	OptOpenAISearchContextAlias: {Provider: ProviderOpenAI, Role: RoleAsk},
	OptAnthropicMaxUses:         {Provider: ProviderAnthropic, Role: RoleAsk},
	OptAnthropicMaxUsesAlias:    {Provider: ProviderAnthropic, Role: RoleAsk},
}

// LookupOptionOwner 查询扩展参数键名（或其兼容别名，大小写与空白不敏感）归属的 Provider 与角色。
// 通用参数（如 fresh）与未知键返回 ok=false。
func LookupOptionOwner(key string) (OptionOwner, bool) {
	norm := strings.ToLower(strings.TrimSpace(key))
	if norm == "" {
		return OptionOwner{}, false
	}
	owner, ok := optionOwners[norm]
	return owner, ok
}

// IsFreshFetchOption 判断按次扩展参数是否显式要求绕过缓存实时抓取（fresh=true/1/yes/on，键大小写与空白不敏感）。
func IsFreshFetchOption(opts map[string]string) bool {
	v, ok := ParseBoolOption(LookupOption(opts, OptFetchFresh))
	return ok && v
}
