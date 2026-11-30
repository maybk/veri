package config

import (
	"reflect"
	"strings"
)

// ProvidersConfig 汇总各内置 Provider 的独立配置。
type ProvidersConfig struct {
	DeepSeek   DeepSeekConfig   `toml:"deepseek" json:"deepseek"`
	Keenable   KeenableConfig   `toml:"keenable" json:"keenable"`
	Zhihu      ZhihuConfig      `toml:"zhihu" json:"zhihu"`
	ZhihuWeb   ZhihuWebConfig   `toml:"zhihu_web" json:"zhihu_web"`
	Exa        ExaConfig        `toml:"exa" json:"exa"`
	TinyFish   TinyFishConfig   `toml:"tinyfish" json:"tinyfish"`
	TencentWSA TencentWSAConfig `toml:"tencent_wsa" json:"tencent_wsa"`
	Tavily     TavilyConfig     `toml:"tavily" json:"tavily"`
	Brave      BraveConfig      `toml:"brave" json:"brave"`
	Linkup     LinkupConfig     `toml:"linkup" json:"linkup"`
	Parallel   ParallelConfig   `toml:"parallel" json:"parallel"`
	Firecrawl  FirecrawlConfig  `toml:"firecrawl" json:"firecrawl"`
	XAI        XAIConfig        `toml:"xai" json:"xai"`
	OpenAI     OpenAIConfig     `toml:"openai" json:"openai"`
	Anthropic  AnthropicConfig  `toml:"anthropic" json:"anthropic"`
	GitHub     GitHubConfig     `toml:"github" json:"github"`
	Local      LocalConfig      `toml:"local" json:"local"`
}

// DeepSeekConfig 配置 DeepSeek Search、Fetch 与按需开启的联网问答 API。
type DeepSeekConfig struct {
	Enabled        bool     `toml:"enabled" json:"enabled"`
	APIKey         string   `toml:"api_key" json:"api_key"`
	BaseURL        string   `toml:"base_url" json:"base_url"`
	Timeout        Duration `toml:"timeout" json:"timeout"`
	FetchTimeout   Duration `toml:"fetch_timeout" json:"fetch_timeout"`
	Concurrency    int      `toml:"concurrency" json:"concurrency"`
	AskEnabled     bool     `toml:"ask_enabled" json:"ask_enabled"`
	AskConcurrency int      `toml:"ask_concurrency" json:"ask_concurrency"`
	AskModel       string   `toml:"ask_model,omitempty" json:"ask_model,omitempty"`
	DeepEffort     string   `toml:"deep_effort" json:"deep_effort"` // low | high | max
	Weight         float64  `toml:"weight" json:"weight"`
	QPS            float64  `toml:"qps" json:"qps"`
	PriceSearch    string   `toml:"price_search,omitempty" json:"price_search,omitempty"`
	PriceFetch     string   `toml:"price_fetch,omitempty" json:"price_fetch,omitempty"`
}

// ExaConfig 配置 Exa Search & Contents API。
type ExaConfig struct {
	Enabled      bool     `toml:"enabled" json:"enabled"`
	APIKey       string   `toml:"api_key" json:"api_key"`
	BaseURL      string   `toml:"base_url" json:"base_url"`
	SearchType   string   `toml:"search_type" json:"search_type"` // lite | auto | deep-lite | deep
	AllowOver10  bool     `toml:"allow_over_10" json:"allow_over_10"`
	Timeout      Duration `toml:"timeout" json:"timeout"`
	FetchTimeout Duration `toml:"fetch_timeout" json:"fetch_timeout"`
	Concurrency  int      `toml:"concurrency" json:"concurrency"`
	Weight       float64  `toml:"weight" json:"weight"`
	QPS          float64  `toml:"qps" json:"qps"`
}

// TinyFishConfig 配置 TinySearch & TinyFetch API。
type TinyFishConfig struct {
	Enabled      bool     `toml:"enabled" json:"enabled"`
	APIKey       string   `toml:"api_key" json:"api_key"`
	SearchURL    string   `toml:"search_url" json:"search_url"`
	FetchURL     string   `toml:"fetch_url" json:"fetch_url"`
	Timeout      Duration `toml:"timeout" json:"timeout"`
	FetchTimeout Duration `toml:"fetch_timeout" json:"fetch_timeout"`
	Concurrency  int      `toml:"concurrency" json:"concurrency"`
	Weight       float64  `toml:"weight" json:"weight"`
	QPS          float64  `toml:"qps" json:"qps"`
	PriceSearch  string   `toml:"price_search,omitempty" json:"price_search,omitempty"`
	PriceFetch   string   `toml:"price_fetch,omitempty" json:"price_fetch,omitempty"`
}

// TencentWSAConfig 配置腾讯云联网搜索 SearchPro API。
type TencentWSAConfig struct {
	Enabled     bool     `toml:"enabled" json:"enabled"`
	APIKey      string   `toml:"api_key" json:"api_key"`
	Edition     string   `toml:"edition" json:"edition"` // lite | standard | flagship
	BaseURL     string   `toml:"base_url" json:"base_url"`
	Timeout     Duration `toml:"timeout" json:"timeout"`
	Concurrency int      `toml:"concurrency" json:"concurrency"`
	Weight      float64  `toml:"weight" json:"weight"`
	QPS         float64  `toml:"qps" json:"qps"`
	PriceSearch string   `toml:"price_search,omitempty" json:"price_search,omitempty"`
}

// TavilyConfig 配置 Tavily Search & Extract API。
type TavilyConfig struct {
	Enabled      bool     `toml:"enabled" json:"enabled"`
	APIKey       string   `toml:"api_key" json:"api_key"`
	BaseURL      string   `toml:"base_url" json:"base_url"`
	SearchDepth  string   `toml:"search_depth" json:"search_depth"`   // ultra-fast | fast | basic | advanced
	ExtractDepth string   `toml:"extract_depth" json:"extract_depth"` // basic | advanced
	Timeout      Duration `toml:"timeout" json:"timeout"`
	FetchTimeout Duration `toml:"fetch_timeout" json:"fetch_timeout"`
	Concurrency  int      `toml:"concurrency" json:"concurrency"`
	Weight       float64  `toml:"weight" json:"weight"`
	QPS          float64  `toml:"qps" json:"qps"`
	PriceCredit  string   `toml:"price_credit,omitempty" json:"price_credit,omitempty"`
}

// BraveConfig 配置 Brave LLM Context & Web Search API。
type BraveConfig struct {
	Enabled     bool     `toml:"enabled" json:"enabled"`
	APIKey      string   `toml:"api_key" json:"api_key"`
	BaseURL     string   `toml:"base_url" json:"base_url"`
	Mode        string   `toml:"mode" json:"mode"` // auto | context | web
	Timeout     Duration `toml:"timeout" json:"timeout"`
	Concurrency int      `toml:"concurrency" json:"concurrency"`
	Weight      float64  `toml:"weight" json:"weight"`
	QPS         float64  `toml:"qps" json:"qps"`
	PriceSearch string   `toml:"price_search,omitempty" json:"price_search,omitempty"`
}

// KeenableConfig 配置 Keenable Search & Fetch API。
type KeenableConfig struct {
	Enabled      bool     `toml:"enabled" json:"enabled"`
	APIKey       string   `toml:"api_key" json:"api_key"`
	BaseURL      string   `toml:"base_url" json:"base_url"`
	Mode         string   `toml:"mode" json:"mode"` // pro | realtime
	Timeout      Duration `toml:"timeout" json:"timeout"`
	FetchTimeout Duration `toml:"fetch_timeout" json:"fetch_timeout"`
	Concurrency  int      `toml:"concurrency" json:"concurrency"`
	Weight       float64  `toml:"weight" json:"weight"`
	QPS          float64  `toml:"qps" json:"qps"`
	PriceCredit  string   `toml:"price_credit,omitempty" json:"price_credit,omitempty"`
}

// ZhihuConfig 配置知乎开放平台站内搜索 API（与 zhihu_web 共享同一份 api_key / ZHIHU_API_KEY）。
type ZhihuConfig struct {
	Enabled     bool     `toml:"enabled" json:"enabled"`
	APIKey      string   `toml:"api_key" json:"api_key"`
	BaseURL     string   `toml:"base_url" json:"base_url"`
	Timeout     Duration `toml:"timeout" json:"timeout"`
	Concurrency int      `toml:"concurrency" json:"concurrency"`
	Weight      float64  `toml:"weight" json:"weight"`
	QPS         float64  `toml:"qps" json:"qps"`
	PriceSearch string   `toml:"price_search,omitempty" json:"price_search,omitempty"`
}

// ZhihuWebConfig 配置知乎开放平台全网搜索 API（自动共享 providers.zhihu / ZHIHU_API_KEY 凭据）。
type ZhihuWebConfig struct {
	Enabled     bool     `toml:"enabled" json:"enabled"`
	BaseURL     string   `toml:"base_url" json:"base_url"`
	SearchDB    string   `toml:"search_db" json:"search_db"` // all | realtime | static
	Timeout     Duration `toml:"timeout" json:"timeout"`
	Concurrency int      `toml:"concurrency" json:"concurrency"`
	Weight      float64  `toml:"weight" json:"weight"`
	QPS         float64  `toml:"qps" json:"qps"`
	PriceSearch string   `toml:"price_search,omitempty" json:"price_search,omitempty"`
}

// LinkupConfig 配置 Linkup Search & Fetch API。
type LinkupConfig struct {
	Enabled      bool     `toml:"enabled" json:"enabled"`
	APIKey       string   `toml:"api_key" json:"api_key"`
	BaseURL      string   `toml:"base_url" json:"base_url"`
	Depth        string   `toml:"depth" json:"depth"`           // flash | fast | standard | deep
	FetchMode    string   `toml:"fetch_mode" json:"fetch_mode"` // standard | pro
	RenderJS     bool     `toml:"render_js" json:"render_js"`
	Timeout      Duration `toml:"timeout" json:"timeout"`
	FetchTimeout Duration `toml:"fetch_timeout" json:"fetch_timeout"`
	Concurrency  int      `toml:"concurrency" json:"concurrency"`
	Weight       float64  `toml:"weight" json:"weight"`
	QPS          float64  `toml:"qps" json:"qps"`
	PriceSearch  string   `toml:"price_search,omitempty" json:"price_search,omitempty"`
	PriceFetch   string   `toml:"price_fetch,omitempty" json:"price_fetch,omitempty"`
}

// ParallelConfig 配置 Parallel Search & Extract REST v1 API。
type ParallelConfig struct {
	Enabled      bool     `toml:"enabled" json:"enabled"`
	APIKey       string   `toml:"api_key" json:"api_key"`
	BaseURL      string   `toml:"base_url" json:"base_url"`
	Mode         string   `toml:"mode" json:"mode"` // turbo | fast | basic | advanced
	Timeout      Duration `toml:"timeout" json:"timeout"`
	FetchTimeout Duration `toml:"fetch_timeout" json:"fetch_timeout"`
	Concurrency  int      `toml:"concurrency" json:"concurrency"`
	Weight       float64  `toml:"weight" json:"weight"`
	QPS          float64  `toml:"qps" json:"qps"`
	PriceSearch  string   `toml:"price_search,omitempty" json:"price_search,omitempty"`
	PriceFetch   string   `toml:"price_fetch,omitempty" json:"price_fetch,omitempty"`
}

// FirecrawlConfig 配置 Firecrawl v2 Scrape & Search API（支持官方云端与开源自托管）。
type FirecrawlConfig struct {
	Enabled      bool     `toml:"enabled" json:"enabled"`
	APIKey       string   `toml:"api_key" json:"api_key"`
	BaseURL      string   `toml:"base_url" json:"base_url"`
	Proxy        string   `toml:"proxy" json:"proxy"` // auto | basic | enhanced
	MaxPDFPages  int      `toml:"max_pdf_pages" json:"max_pdf_pages"`
	Timeout      Duration `toml:"timeout" json:"timeout"`
	FetchTimeout Duration `toml:"fetch_timeout" json:"fetch_timeout"`
	Concurrency  int      `toml:"concurrency" json:"concurrency"`
	Weight       float64  `toml:"weight" json:"weight"`
	QPS          float64  `toml:"qps" json:"qps"`
	PriceCredit  string   `toml:"price_credit,omitempty" json:"price_credit,omitempty"`
}

// XAIConfig 配置 xAI Responses API（web_search / x_search 联网问答，支持官方与兼容中转端点）。
type XAIConfig struct {
	Enabled        bool              `toml:"enabled" json:"enabled"`
	APIKey         string            `toml:"api_key" json:"api_key"`
	BaseURL        string            `toml:"base_url" json:"base_url"`
	Sources        []string          `toml:"sources" json:"sources"` // web | x
	AskConcurrency int               `toml:"ask_concurrency" json:"ask_concurrency"`
	QuickModel     string            `toml:"quick_model,omitempty" json:"quick_model,omitempty"`
	DeepModel      string            `toml:"deep_model,omitempty" json:"deep_model,omitempty"`
	CustomHeaders  map[string]string `toml:"custom_headers,omitempty" json:"custom_headers,omitempty"`
}

// OpenAIConfig 配置 OpenAI 双协议联网问答源（支持 Responses API 与 Chat Completions API，以及官方与第三方兼容端点）。
type OpenAIConfig struct {
	Enabled        bool              `toml:"enabled" json:"enabled"`
	APIKey         string            `toml:"api_key" json:"api_key"`
	BaseURL        string            `toml:"base_url" json:"base_url"`
	WireAPI        string            `toml:"wire_api" json:"wire_api"`               // responses | chat_completions
	AuthHeader     string            `toml:"auth_header" json:"auth_header"`         // authorization | api-key | x-api-key
	WebSearchTool  string            `toml:"web_search_tool" json:"web_search_tool"` // web_search | web_search_preview | none（或自定义标识符）
	QuickModel     string            `toml:"quick_model,omitempty" json:"quick_model,omitempty"`
	DeepModel      string            `toml:"deep_model,omitempty" json:"deep_model,omitempty"`
	DeepEffort     string            `toml:"deep_effort" json:"deep_effort"` // "" | none | low | medium | high
	AskConcurrency int               `toml:"ask_concurrency" json:"ask_concurrency"`
	CustomHeaders  map[string]string `toml:"custom_headers,omitempty" json:"custom_headers,omitempty"`
}

// AnthropicConfig 配置 Anthropic Messages 通用协议源（支持官方 Claude 与国内/三方 Anthropic 兼容端点）。
type AnthropicConfig struct {
	Enabled            bool              `toml:"enabled" json:"enabled"`
	APIKey             string            `toml:"api_key" json:"api_key"`
	BaseURL            string            `toml:"base_url" json:"base_url"`
	AuthHeader         string            `toml:"auth_header" json:"auth_header"` // x-api-key | authorization
	WebSearchTool      string            `toml:"web_search_tool" json:"web_search_tool"`
	QuickModel         string            `toml:"quick_model,omitempty" json:"quick_model,omitempty"`
	DeepModel          string            `toml:"deep_model,omitempty" json:"deep_model,omitempty"`
	MaxUses            int               `toml:"max_uses" json:"max_uses"`
	DeepThinkingBudget int               `toml:"deep_thinking_budget" json:"deep_thinking_budget"`
	AskConcurrency     int               `toml:"ask_concurrency" json:"ask_concurrency"`
	CustomHeaders      map[string]string `toml:"custom_headers,omitempty" json:"custom_headers,omitempty"`
}

// GitHubConfig 配置 GitHub 专用提取器。
type GitHubConfig struct {
	Enabled     bool     `toml:"enabled" json:"enabled"`
	Token       string   `toml:"token" json:"token"`
	APIBaseURL  string   `toml:"api_base_url" json:"api_base_url"`
	RawBaseURL  string   `toml:"raw_base_url" json:"raw_base_url"`
	Timeout     Duration `toml:"timeout" json:"timeout"`
	Concurrency int      `toml:"concurrency" json:"concurrency"`
}

// LocalConfig 配置本地纯 Go 正文提取器。
type LocalConfig struct {
	Enabled     bool     `toml:"enabled" json:"enabled"`
	Timeout     Duration `toml:"timeout" json:"timeout"`
	Concurrency int      `toml:"concurrency" json:"concurrency"`
}

// IsEnabled 按 toml 标签读取指定 Provider 的配置启用开关。
func (p ProvidersConfig) IsEnabled(provider string) bool {
	enabled := false
	_ = walkProviderFields(&p, func(provName, fieldTag string, val reflect.Value) error {
		if provName == provider && fieldTag == "enabled" && val.Kind() == reflect.Bool {
			enabled = val.Bool()
		}
		return nil
	})
	return enabled
}

// CredentialSpec 按 toml 标签读取指定 Provider 的凭据配置字符串（无需手写 switch）。
func (p ProvidersConfig) CredentialSpec(provider string) string {
	return p.CredentialSpecs()[provider]
}

// CredentialSpecs 一次遍历按 toml 标签收集全部 Provider 的凭据配置字符串映射。
func (p ProvidersConfig) CredentialSpecs() map[string]string {
	out := make(map[string]string, reflect.ValueOf(p).NumField())
	_ = walkProviderFields(&p, func(provName, fieldTag string, val reflect.Value) error {
		if isSecretTOMLTag(fieldTag) && val.Kind() == reflect.String {
			out[provName] = val.String()
		}
		return nil
	})
	return out
}

// SearchWeights 按 toml 标签收集全部检索源的 RRF 融合权重映射。
func (p ProvidersConfig) SearchWeights() map[string]float64 {
	out := make(map[string]float64)
	_ = walkProviderFields(&p, func(provName, fieldTag string, val reflect.Value) error {
		if fieldTag == "weight" && val.Kind() == reflect.Float64 {
			out[provName] = val.Float()
		}
		return nil
	})
	return out
}

func isSecretTOMLTag(tag string) bool {
	return tag == "api_key" || tag == "token" || tag == "secret" ||
		strings.HasSuffix(tag, "_key") || strings.HasSuffix(tag, "_token")
}

func isURLTOMLTag(tag string) bool {
	return tag == "url" || strings.HasSuffix(tag, "_url")
}

func tomlTagName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("toml"), ",")
	return strings.TrimSpace(name)
}

func walkProviderFields(p *ProvidersConfig, visit func(provName, fieldTag string, val reflect.Value) error) error {
	if p == nil {
		return nil
	}
	for provField, provVal := range reflect.ValueOf(p).Elem().Fields() {
		provTag := tomlTagName(provField)
		if provTag == "" || provVal.Kind() != reflect.Struct {
			continue
		}
		for field, fieldVal := range provVal.Fields() {
			fTag := tomlTagName(field)
			if fTag == "" {
				continue
			}
			if err := visit(provTag, fTag, fieldVal); err != nil {
				return err
			}
		}
	}
	return nil
}
