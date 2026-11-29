package openai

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

// Options 配置 OpenAI 双协议联网问答适配器实例参数。
type Options struct {
	Keys              []string
	BaseURL           string
	WireAPI           string // responses | chat_completions
	AuthHeader        string // authorization | api-key | x-api-key
	WebSearchTool     string // web_search | web_search_preview | none（或自定义标识符）
	QuickModel        string
	DeepModel         string
	DeepEffort        string // none | low | medium | high
	AnswerTimeout     time.Duration
	AnswerDeepTimeout time.Duration
	AnswerConcurrency int
	Headers           map[string]string
}

// Provider 实现基于 OpenAI Responses API 与 Chat Completions API 的双协议 core.Answerer。
type Provider struct {
	baseURL           string
	wireAPI           string
	authHeaderMode    string
	webSearchTool     string
	quickModel        string
	deepModel         string
	deepEffort        string
	answerTimeout     time.Duration
	answerDeepTimeout time.Duration
	headers           map[string]string
	client            *httpx.Client
	pool              *keypool.Pool
	gate              *httpx.Gate
	nowFn             func() time.Time
}

// New 构造 OpenAI 双协议 Provider；未配置密钥时返回 (nil, false, nil)。
func New(opts Options, client *httpx.Client) (*Provider, bool, error) {
	pool := keypool.New(opts.Keys...)
	if pool.Size() == 0 {
		return nil, false, nil
	}
	base, err := httpx.ResolveAPIBaseURL(opts.BaseURL, DefaultBaseURL)
	if err != nil {
		return nil, false, err
	}

	wireAPI := strings.ToLower(strings.TrimSpace(opts.WireAPI))
	if wireAPI == "" {
		wireAPI = DefaultWireAPI
	}
	if wireAPI != spec.OpenAIWireAPIResponses && wireAPI != spec.OpenAIWireAPIChatCompletions {
		return nil, false, core.NewError(
			core.CodeInvalidArgument,
			fmt.Sprintf("invalid openai wire_api %q: expected responses or chat_completions", opts.WireAPI),
		).WithProvider(ProviderName)
	}

	authMode := strings.ToLower(strings.TrimSpace(opts.AuthHeader))
	if authMode == "" {
		authMode = DefaultAuthHeader
	}
	switch authMode {
	case spec.OpenAIAuthHeaderAuthorization, spec.OpenAIAuthHeaderAPIKey, spec.OpenAIAuthHeaderXAPIKey:
	default:
		return nil, false, core.NewError(
			core.CodeInvalidArgument,
			fmt.Sprintf("invalid openai auth_header %q: expected authorization, api-key, or x-api-key", opts.AuthHeader),
		).WithProvider(ProviderName)
	}

	tool := strings.TrimSpace(opts.WebSearchTool)
	if tool == "" {
		tool = DefaultWebSearchTool
	}

	effort := strings.ToLower(strings.TrimSpace(opts.DeepEffort))
	if effort == spec.OpenAIEffortNone {
		effort = ""
	}
	if effort != "" &&
		effort != spec.OpenAIEffortLow &&
		effort != spec.OpenAIEffortMedium &&
		effort != spec.OpenAIEffortHigh {
		return nil, false, core.NewError(
			core.CodeInvalidArgument,
			fmt.Sprintf("invalid openai deep_effort %q: expected none, low, medium, or high", opts.DeepEffort),
		).WithProvider(ProviderName)
	}

	quickModel := strings.TrimSpace(opts.QuickModel)
	deepModel := strings.TrimSpace(opts.DeepModel)
	if wireAPI == spec.OpenAIWireAPIChatCompletions {
		if quickModel == "" {
			quickModel = DefaultChatModel
		}
		if deepModel == "" {
			deepModel = quickModel
		}
	} else {
		if quickModel == "" {
			quickModel = DefaultQuickModel
		}
		if deepModel == "" {
			deepModel = DefaultDeepModel
		}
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

	var headers map[string]string
	if len(opts.Headers) > 0 {
		headers = maps.Clone(opts.Headers)
	}

	return &Provider{
		baseURL:           base,
		wireAPI:           wireAPI,
		authHeaderMode:    authMode,
		webSearchTool:     tool,
		quickModel:        quickModel,
		deepModel:         deepModel,
		deepEffort:        effort,
		answerTimeout:     answerTimeout,
		answerDeepTimeout: answerDeepTimeout,
		headers:           headers,
		client:            client,
		pool:              pool,
		gate:              httpx.NewGate(conc, 0),
		nowFn:             time.Now,
	}, true, nil
}

// Name 返回 Provider 唯一标识。
func (p *Provider) Name() string { return ProviderName }

// BaseURL 返回生效的 API 基础端点。
func (p *Provider) BaseURL() string { return p.baseURL }

// Capabilities 实现 core.Provider 基础能力声明（仅承担 Answerer 角色）。
func (p *Provider) Capabilities() core.Capabilities { return core.Capabilities{} }

var _ core.Answerer = (*Provider)(nil)

// AnswerCapabilities 按生效协议与联网工具类型保守返回原生过滤能力：
// 仅 Responses API 的标准 web_search 工具支持原生 allowed_domains 与 blocked_domains（最多各 100 个域名）；
// Chat Completions、web_search_preview、none 或自定义工具均声明零原生过滤，避免向不兼容端点发送未知字段。
func (p *Provider) AnswerCapabilities(_ *core.AskRequest) (core.AnswerCaps, error) {
	if p.wireAPI == spec.OpenAIWireAPIResponses && supportsResponsesDomainFilters(p.webSearchTool) {
		return core.AnswerCaps{
			Sites:                        maxDomainFilters,
			ExcludeSites:                 maxDomainFilters,
			SiteExcludeMutuallyExclusive: false,
			SitePaths:                    false,
			Freshness:                    core.TimeNone,
			PublishedDates:               false,
		}, nil
	}
	return core.AnswerCaps{
		Freshness:      core.TimeNone,
		PublishedDates: false,
	}, nil
}

func (p *Provider) authHeaderSpec() (header, prefix string) {
	switch p.authHeaderMode {
	case spec.OpenAIAuthHeaderAPIKey:
		return spec.HeaderAzureAPIKey, ""
	case spec.OpenAIAuthHeaderXAPIKey:
		return spec.HeaderAPIKey, ""
	default:
		return spec.HeaderAuthorization, spec.AuthBearerPrefix
	}
}

func supportsResponsesDomainFilters(toolType string) bool {
	lower := strings.ToLower(strings.TrimSpace(toolType))
	return lower == spec.OpenAIWebSearchToolDefault || lower == webSearchToolVersioned
}

func isWebSearchDisabled(toolType string) bool {
	return strings.EqualFold(strings.TrimSpace(toolType), spec.OpenAIWebSearchToolNone)
}
