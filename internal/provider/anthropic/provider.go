package anthropic

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/keypool"
	"veri/internal/spec"
)

// Options 配置 Anthropic Messages 通用协议适配器实例参数。
type Options struct {
	Keys               []string
	BaseURL            string
	AuthHeader         string // x-api-key | authorization
	WebSearchTool      string
	QuickModel         string
	DeepModel          string
	MaxUses            int
	DeepThinkingBudget int
	AnswerTimeout      time.Duration
	AnswerDeepTimeout  time.Duration
	AnswerConcurrency  int
	Headers            map[string]string
}

// Provider 实现基于 Anthropic Messages API 的通用协议 core.Answerer。
type Provider struct {
	baseURL            string
	authHeaderMode     string
	webSearchTool      string
	quickModel         string
	deepModel          string
	maxUses            int
	deepThinkingBudget int
	answerTimeout      time.Duration
	answerDeepTimeout  time.Duration
	headers            map[string]string
	client             *httpx.Client
	pool               *keypool.Pool
	gate               *httpx.Gate
	nowFn              func() time.Time
}

// New 构造 Anthropic Messages 通用协议 Provider；未配置密钥时返回 (nil, false, nil)。
func New(opts Options, client *httpx.Client) (*Provider, bool, error) {
	pool := keypool.New(opts.Keys...)
	if pool.Size() == 0 {
		return nil, false, nil
	}
	base, err := httpx.ResolveAPIBaseURL(opts.BaseURL, DefaultBaseURL)
	if err != nil {
		return nil, false, err
	}
	authMode := strings.ToLower(strings.TrimSpace(opts.AuthHeader))
	if authMode == "" {
		authMode = DefaultAuthHeader
	}
	if authMode != spec.AnthropicAuthHeaderAPIKey && authMode != spec.AnthropicAuthHeaderAuthorization {
		return nil, false, core.NewError(
			core.CodeInvalidArgument,
			fmt.Sprintf("invalid anthropic auth_header %q: expected x-api-key or authorization", opts.AuthHeader),
		).WithProvider(ProviderName)
	}

	tool := strings.TrimSpace(opts.WebSearchTool)
	if tool == "" {
		tool = DefaultWebSearchTool
	}
	quickModel := strings.TrimSpace(opts.QuickModel)
	if quickModel == "" {
		quickModel = DefaultQuickModel
	}
	deepModel := strings.TrimSpace(opts.DeepModel)
	if deepModel == "" {
		deepModel = DefaultDeepModel
	}
	if opts.MaxUses < 0 || opts.MaxUses > maxMaxUses {
		return nil, false, core.NewError(
			core.CodeInvalidArgument,
			fmt.Sprintf("invalid anthropic max_uses %d: expected integer between 0 and %d", opts.MaxUses, maxMaxUses),
		).WithProvider(ProviderName)
	}
	thinkingBudget := opts.DeepThinkingBudget
	if thinkingBudget <= 0 {
		thinkingBudget = DefaultDeepThinkingBudget
	}
	if thinkingBudget < minThinkingBudget {
		thinkingBudget = minThinkingBudget
	}
	answerTimeout := opts.AnswerTimeout
	if answerTimeout <= 0 {
		answerTimeout = DefaultAnswerTimeout
	}
	answerDeepTimeout := opts.AnswerDeepTimeout
	if answerDeepTimeout <= 0 {
		answerDeepTimeout = DefaultAnswerDeepTimeout
	}
	conc := opts.AnswerConcurrency
	if conc <= 0 {
		conc = DefaultAnswerConcurrency
	}

	headers := make(map[string]string, len(opts.Headers)+1)
	if len(opts.Headers) > 0 {
		maps.Copy(headers, opts.Headers)
	}
	if !hasHeaderFold(headers, headerAnthropicVersion) {
		headers[headerAnthropicVersion] = defaultAPIVersion
	}

	return &Provider{
		baseURL:            base,
		authHeaderMode:     authMode,
		webSearchTool:      tool,
		quickModel:         quickModel,
		deepModel:          deepModel,
		maxUses:            opts.MaxUses,
		deepThinkingBudget: thinkingBudget,
		answerTimeout:      answerTimeout,
		answerDeepTimeout:  answerDeepTimeout,
		headers:            headers,
		client:             client,
		pool:               pool,
		gate:               httpx.NewGate(conc, 0),
		nowFn:              time.Now,
	}, true, nil
}

// Name 返回 Provider 唯一标识。
func (p *Provider) Name() string { return ProviderName }

// BaseURL 返回生效的 API 基础端点。
func (p *Provider) BaseURL() string { return p.baseURL }

// Capabilities 实现 core.Provider 基础能力声明（仅承担 Answerer 角色）。
func (p *Provider) Capabilities() core.Capabilities { return core.Capabilities{} }

var _ core.Answerer = (*Provider)(nil)

// AnswerCapabilities 按当前配置的联网工具类型保守返回原生过滤能力：
// 仅标准 web_search_* 工具声明原生域名白名单/黑名单（互斥且支持路径前缀）；
// 自定义工具类型（如 deepseek_web_search）一律声明零原生过滤，避免向不兼容端点发送未知字段引发 400。
func (p *Provider) AnswerCapabilities(_ *core.AskRequest) (core.AnswerCaps, error) {
	if !isStandardWebSearchTool(p.webSearchTool) {
		return core.AnswerCaps{
			Freshness:      core.TimeNone,
			PublishedDates: false,
		}, nil
	}
	return core.AnswerCaps{
		Sites:                        maxDomainFilters,
		ExcludeSites:                 maxDomainFilters,
		SiteExcludeMutuallyExclusive: true,
		SitePaths:                    true,
		Freshness:                    core.TimeNone,
		PublishedDates:               false,
	}, nil
}

func isStandardWebSearchTool(toolType string) bool {
	lower := strings.ToLower(strings.TrimSpace(toolType))
	return lower == "web_search" || strings.HasPrefix(lower, "web_search_")
}

func deriveToolName(toolType string) string {
	if isStandardWebSearchTool(toolType) {
		return "web_search"
	}
	return strings.TrimSpace(toolType)
}

func hasHeaderFold(headers map[string]string, target string) bool {
	for k := range headers {
		if strings.EqualFold(strings.TrimSpace(k), target) {
			return true
		}
	}
	return false
}
