// Package config 负责 veri 的 TOML 配置文件解码、未知键向前兼容诊断、环境变量合并、密钥来源解析与配置脱敏展示。
//
// 依赖边界：仅依赖标准库、clikit/{storage,credentials,redact}、internal/{core,spec} 与 github.com/BurntSushi/toml。
package config

import (
	"reflect"
	"time"
)

// Config 是 veri 的完整生效配置树。
type Config struct {
	UI        UIConfig        `toml:"ui" json:"ui"`
	Search    SearchConfig    `toml:"search" json:"search"`
	Fetch     FetchConfig     `toml:"fetch" json:"fetch"`
	Ask       AskConfig       `toml:"ask" json:"ask"`
	Cache     CacheConfig     `toml:"cache" json:"cache"`
	MCP       MCPConfig       `toml:"mcp" json:"mcp"`
	Network   NetworkConfig   `toml:"network" json:"network"`
	Providers ProvidersConfig `toml:"providers" json:"providers"`
}

// UIConfig 控制人类终端界面的语言偏好。
type UIConfig struct {
	Lang string `toml:"lang" json:"lang"` // auto | zh | en
}

// SearchConfig 控制检索链、策略、超时与过滤行为。
type SearchConfig struct {
	Providers             []string `toml:"providers" json:"providers"`
	ProvidersGlobal       []string `toml:"providers_global,omitempty" json:"providers_global,omitempty"`
	FusionProviders       []string `toml:"fusion_providers,omitempty" json:"fusion_providers,omitempty"`
	FusionProvidersGlobal []string `toml:"fusion_providers_global,omitempty" json:"fusion_providers_global,omitempty"`
	Strategy              string   `toml:"strategy" json:"strategy"`
	Count                 int      `toml:"count" json:"count"`
	Detail                string   `toml:"detail" json:"detail"`
	Timeout               Duration `toml:"timeout" json:"timeout"`
	FallbackOnEmpty       bool     `toml:"fallback_on_empty" json:"fallback_on_empty"`
	StrictFilters         bool     `toml:"strict_filters" json:"strict_filters"`
	FusionK               int      `toml:"fusion_k" json:"fusion_k"`
	SummaryMaxChars       int      `toml:"summary_max_chars" json:"summary_max_chars"`
	ContentMaxChars       int      `toml:"content_max_chars" json:"content_max_chars"`
	MaxChars              int      `toml:"max_chars" json:"max_chars"`
}

// FetchConfig 控制网页正文提取链、质量闸门与体积上限。
type FetchConfig struct {
	Strategy        string   `toml:"strategy" json:"strategy"`
	Providers       []string `toml:"providers" json:"providers"`
	ProvidersGlobal []string `toml:"providers_global,omitempty" json:"providers_global,omitempty"`
	Timeout         Duration `toml:"timeout" json:"timeout"`
	MaxBytes        ByteSize `toml:"max_bytes" json:"max_bytes"`
	MinContentChars int      `toml:"min_content_chars" json:"min_content_chars"`
	RespectRobots   bool     `toml:"respect_robots" json:"respect_robots"`
	UserAgent       string   `toml:"user_agent" json:"user_agent"`
	MaxChars        int      `toml:"max_chars" json:"max_chars"`
}

// AskConfig 控制联网检索合成回答总开关、默认回退链、深度、超时、过滤策略及 CLI / MCP 分域覆写。
type AskConfig struct {
	Enabled         bool         `toml:"enabled" json:"enabled"`
	Providers       []string     `toml:"providers" json:"providers"`
	ProvidersGlobal []string     `toml:"providers_global,omitempty" json:"providers_global,omitempty"`
	Depth           string       `toml:"depth" json:"depth"`
	Timeout         Duration     `toml:"timeout" json:"timeout"`
	DeepTimeout     Duration     `toml:"deep_timeout" json:"deep_timeout"`
	StrictFilters   bool         `toml:"strict_filters" json:"strict_filters"`
	CLI             AskCLIConfig `toml:"cli" json:"cli"`
	MCP             AskMCPConfig `toml:"mcp" json:"mcp"`
}

// AskCLIConfig 控制 CLI `veri ask` 的可选独立覆写（未设置字段自动继承 [ask].enabled）。
type AskCLIConfig struct {
	Enabled *bool `toml:"enabled,omitempty" json:"enabled,omitempty"`
}

// AskMCPConfig 控制 MCP `web_ask` 工具的可选独立覆写（未设置字段自动继承 [ask].enabled）。
type AskMCPConfig struct {
	Enabled *bool `toml:"enabled,omitempty" json:"enabled,omitempty"`
}

// EffectiveCLI 返回 CLI `veri ask` 经父子继承合并后的最终启用状态。
func (a AskConfig) EffectiveCLI() bool {
	if a.CLI.Enabled != nil {
		return *a.CLI.Enabled
	}
	return a.Enabled
}

// EffectiveMCP 返回 MCP `web_ask` 经父子继承合并后的最终启用状态。
func (a AskConfig) EffectiveMCP() bool {
	if a.MCP.Enabled != nil {
		return *a.MCP.Enabled
	}
	return a.Enabled
}

// CacheConfig 控制统一缓存默认策略、磁盘缓存参数以及 CLI / MCP 分域覆写。
type CacheConfig struct {
	Enabled   bool           `toml:"enabled" json:"enabled"`
	Dir       string         `toml:"dir" json:"dir"`
	FetchTTL  Duration       `toml:"fetch_ttl" json:"fetch_ttl"`
	SearchTTL Duration       `toml:"search_ttl" json:"search_ttl"`
	MaxBytes  ByteSize       `toml:"max_bytes" json:"max_bytes"`
	CLI       CacheCLIConfig `toml:"cli" json:"cli"`
	MCP       CacheMCPConfig `toml:"mcp" json:"mcp"`
}

// CacheCLIConfig 控制 CLI 磁盘缓存的可选独立覆写（未设置字段自动继承 [cache] 全局策略）。
type CacheCLIConfig struct {
	Enabled   *bool     `toml:"enabled,omitempty" json:"enabled,omitempty"`
	FetchTTL  *Duration `toml:"fetch_ttl,omitempty" json:"fetch_ttl,omitempty"`
	SearchTTL *Duration `toml:"search_ttl,omitempty" json:"search_ttl,omitempty"`
}

// CacheMCPConfig 控制 MCP 进程内内存缓存的可选独立覆写与容量上限（未设置字段自动继承 [cache] 全局策略）。
type CacheMCPConfig struct {
	Enabled    *bool     `toml:"enabled,omitempty" json:"enabled,omitempty"`
	FetchTTL   *Duration `toml:"fetch_ttl,omitempty" json:"fetch_ttl,omitempty"`
	SearchTTL  *Duration `toml:"search_ttl,omitempty" json:"search_ttl,omitempty"`
	MaxEntries int       `toml:"max_entries" json:"max_entries"`
}

// EffectiveCachePolicy 描述 CLI 或 MCP 经父子继承合并后的最终生效缓存策略。
type EffectiveCachePolicy struct {
	Enabled    bool
	FetchTTL   time.Duration
	SearchTTL  time.Duration
	MaxEntries int
}

// EffectiveCLI 计算 CLI 磁盘缓存的最终生效策略（子域显式字段优先，未设置项继承顶层 [cache]）。
func (c CacheConfig) EffectiveCLI() EffectiveCachePolicy {
	p := EffectiveCachePolicy{
		Enabled:   c.Enabled,
		FetchTTL:  c.FetchTTL.Duration,
		SearchTTL: c.SearchTTL.Duration,
	}
	if c.CLI.Enabled != nil {
		p.Enabled = *c.CLI.Enabled
	}
	if c.CLI.FetchTTL != nil {
		p.FetchTTL = c.CLI.FetchTTL.Duration
	}
	if c.CLI.SearchTTL != nil {
		p.SearchTTL = c.CLI.SearchTTL.Duration
	}
	return p
}

// EffectiveMCP 计算 MCP 进程内内存缓存的最终生效策略（子域显式字段优先，未设置项继承顶层 [cache]）。
func (c CacheConfig) EffectiveMCP() EffectiveCachePolicy {
	p := EffectiveCachePolicy{
		Enabled:    c.Enabled,
		FetchTTL:   c.FetchTTL.Duration,
		SearchTTL:  c.SearchTTL.Duration,
		MaxEntries: c.MCP.MaxEntries,
	}
	if c.MCP.Enabled != nil {
		p.Enabled = *c.MCP.Enabled
	}
	if c.MCP.FetchTTL != nil {
		p.FetchTTL = c.MCP.FetchTTL.Duration
	}
	if c.MCP.SearchTTL != nil {
		p.SearchTTL = c.MCP.SearchTTL.Duration
	}
	return p
}

// MCPConfig 控制 MCP Server 工具输出格式与上下文预算上限。
type MCPConfig struct {
	TextFormat      string `toml:"text_format" json:"text_format"`
	SearchMaxChars  int    `toml:"search_max_chars" json:"search_max_chars"`
	FetchMaxChars   int    `toml:"fetch_max_chars" json:"fetch_max_chars"`
	ContentMaxChars int    `toml:"content_max_chars" json:"content_max_chars"`
	MaxCount        int    `toml:"max_count" json:"max_count"`
	AskMaxChars     int    `toml:"ask_max_chars" json:"ask_max_chars"`
}

// NetworkConfig 控制外部代理、TUN Fake-IP 放行网段、自动探测与内网抓取开关。
type NetworkConfig struct {
	Proxy        string   `toml:"proxy" json:"proxy"`
	FakeIPCIDRs  []string `toml:"fake_ip_cidrs" json:"fake_ip_cidrs"`
	FakeIPAuto   bool     `toml:"fake_ip_auto" json:"fake_ip_auto"`
	AllowPrivate bool     `toml:"allow_private" json:"allow_private"`
}

// Redacted 按 toml 标签遍历遮蔽全部凭据字段、端点 URL 敏感参数、自定义请求头与代理凭据，返回脱敏后的 Config 副本（防止新增厂商遗漏脱敏）。
func (c Config) Redacted(creds map[string]Credential) Config {
	cp := c
	cp.Network.Proxy = sanitizeConfigURL(cp.Network.Proxy)
	_ = walkProviderFields(&cp.Providers, func(provName, fieldTag string, val reflect.Value) error {
		if !val.CanSet() {
			return nil
		}
		if fieldTag == "custom_headers" && val.Kind() == reflect.Map && val.Type().Key().Kind() == reflect.String && val.Type().Elem().Kind() == reflect.String {
			if val.Len() == 0 {
				return nil
			}
			redactedHeaders := make(map[string]string, val.Len())
			iter := val.MapRange()
			for iter.Next() {
				k := iter.Key().String()
				if safeVal := redactCustomHeaderValue(k, iter.Value().String()); safeVal != "" {
					redactedHeaders[k] = safeVal
				}
			}
			val.Set(reflect.ValueOf(redactedHeaders))
			return nil
		}
		if val.Kind() != reflect.String {
			return nil
		}
		switch {
		case isSecretTOMLTag(fieldTag):
			val.SetString(maskProviderView(val.String(), creds[provName]))
		case isURLTOMLTag(fieldTag):
			val.SetString(sanitizeConfigURL(val.String()))
		}
		return nil
	})
	return cp
}
