package xai

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/keypool"
	"veri/internal/spec"
)

// Options 配置 xAI Responses API 适配器实例参数。
type Options struct {
	Keys              []string
	BaseURL           string
	Sources           []string
	QuickModel        string
	DeepModel         string
	AnswerTimeout     time.Duration
	AnswerDeepTimeout time.Duration
	AnswerConcurrency int
	Headers           map[string]string
}

// Provider 实现基于 xAI Responses API 的 core.Answerer。
type Provider struct {
	baseURL           string
	sources           []string
	quickModel        string
	deepModel         string
	answerTimeout     time.Duration
	answerDeepTimeout time.Duration
	headers           map[string]string
	client            *httpx.Client
	pool              *keypool.Pool
	gate              *httpx.Gate
	nowFn             func() time.Time
}

// New 构造 xAI Provider；若未配置密钥则返回 (nil, false, nil)。
func New(opts Options, client *httpx.Client) (*Provider, bool, error) {
	pool := keypool.New(opts.Keys...)
	if pool.Size() == 0 {
		return nil, false, nil
	}
	base, err := httpx.ResolveAPIBaseURL(opts.BaseURL, DefaultBaseURL)
	if err != nil {
		return nil, false, err
	}
	sources, err := normalizeSources(opts.Sources)
	if err != nil {
		return nil, false, err
	}

	quickModel := strings.TrimSpace(opts.QuickModel)
	if quickModel == "" {
		quickModel = DefaultQuickModel
	}
	deepModel := strings.TrimSpace(opts.DeepModel)
	if deepModel == "" {
		deepModel = DefaultDeepModel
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
		sources:           sources,
		quickModel:        quickModel,
		deepModel:         deepModel,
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

// BaseURL 返回生效的 API 根地址。
func (p *Provider) BaseURL() string { return p.baseURL }

// Capabilities 实现 core.Provider 基础能力声明（xAI 仅承担 Answerer 角色，具体过滤能力由 AnswerCapabilities 动态返回）。
func (p *Provider) Capabilities() core.Capabilities { return core.Capabilities{} }

var _ core.Answerer = (*Provider)(nil)

// AnswerCapabilities 按本次激活的渠道组合（web / x / web,x）动态返回严格准确的原生过滤能力，
// 并前置校验 xAI 专属扩展参数，避免非法参数在 --strict 阶段被误报为过滤能力不足。
// 遵循交集能力原则：仅当所有激活渠道均原生支持某过滤条件时才宣告原生支持，避免 --strict 漏滤；
// 启用 web 渠道时声明 FilterHints，使非 --strict 下仍可按渠道择优下发原生过滤并保持选源一致。
func (p *Provider) AnswerCapabilities(req *core.AskRequest) (core.AnswerCaps, error) {
	sources := p.sources
	if req != nil {
		callOpts, err := p.parseAskOptions(req)
		if err != nil {
			return core.AnswerCaps{}, err
		}
		sources = callOpts.sources
	}
	hasWeb := slices.Contains(sources, spec.XAISourceWeb)
	hasX := slices.Contains(sources, spec.XAISourceX)

	switch {
	case hasWeb && !hasX:
		return core.AnswerCaps{
			Sites:                        maxDomainFilters,
			ExcludeSites:                 maxDomainFilters,
			SiteExcludeMutuallyExclusive: true,
			Freshness:                    core.TimeNone,
			PublishedDates:               false,
			FilterHints:                  true,
		}, nil
	case hasX && !hasWeb:
		return core.AnswerCaps{
			Freshness:      core.TimeAbsolute,
			PublishedDates: false,
		}, nil
	default:
		// 同时启用 web + x 时，web_search 不支持日期过滤、x_search 不支持域名过滤，交集均非全渠道原生；
		// 声明 FilterHints 使非 --strict 模式下各渠道仍原生应用自身支持的过滤维。
		return core.AnswerCaps{
			Freshness:      core.TimeNone,
			PublishedDates: false,
			FilterHints:    true,
		}, nil
	}
}

// resolveSources 按请求参数与过滤条件集中决定本次激活的渠道集合，由 AnswerCapabilities 与 Ask 共用。
// 优先级：
//  1. 显式传入 xai.sources：按传入值生效；若同时传了 handles/exclude_handles 且未含 x，返回冲突错误；
//  2. 未显式传 xai.sources，传了白名单 xai.handles 且未传站点白名单 (-s)：收窄为仅 x；
//  3. 未显式传 xai.sources，传了黑名单 xai.exclude_handles 或同时传了 xai.handles 与 -s：保留配置渠道并确保包含 x；
//  4. 未显式传 xai.sources 且未传 handles，但传了站点白名单 (-s)：若配置含 web 则收窄为仅 web；
//  5. 其余情况：沿用配置渠道（默认 ["web", "x"]）。
func (p *Provider) resolveSources(req *core.AskRequest) ([]string, error) {
	if req == nil {
		return slices.Clone(p.sources), nil
	}
	hasAllowHandles := spec.LookupOption(req.Options, spec.OptXAIHandles, spec.OptXAIHandlesAlias) != ""
	hasExcludeHandles := spec.LookupOption(req.Options, spec.OptXAIExcludeHandles, spec.OptXAIExcludeHandlesAlias) != ""
	hasAnyHandles := hasAllowHandles || hasExcludeHandles

	if raw := spec.LookupOption(req.Options, spec.OptXAISources, spec.OptXAISourcesAlias); raw != "" {
		parsed, err := parseSourcesList(raw)
		if err != nil {
			return nil, core.AsError(err).WithNoFallback()
		}
		if hasAnyHandles && !slices.Contains(parsed, spec.XAISourceX) {
			return nil, core.NewError(
				core.CodeInvalidArgument,
				"xai.handles and xai.exclude_handles require x in xai.sources",
			).WithProvider(ProviderName).WithNoFallback()
		}
		return parsed, nil
	}

	if hasAllowHandles && len(req.Filters.Sites) == 0 {
		return []string{spec.XAISourceX}, nil
	}
	if hasAnyHandles {
		out := slices.Clone(p.sources)
		if !slices.Contains(out, spec.XAISourceX) {
			out = append(out, spec.XAISourceX)
		}
		return out, nil
	}

	if len(req.Filters.Sites) > 0 && slices.Contains(p.sources, spec.XAISourceWeb) {
		return []string{spec.XAISourceWeb}, nil
	}
	return slices.Clone(p.sources), nil
}

func defaultSources() []string {
	return []string{spec.XAISourceWeb, spec.XAISourceX}
}

func normalizeSources(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return defaultSources(), nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		v := strings.ToLower(strings.TrimSpace(item))
		if v == "" {
			continue
		}
		if v != spec.XAISourceWeb && v != spec.XAISourceX {
			return nil, core.NewError(core.CodeInvalidArgument, fmt.Sprintf("invalid xAI source %q: expected web or x", item)).
				WithProvider(ProviderName)
		}
		if _, dup := seen[v]; !dup {
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return defaultSources(), nil
	}
	return out, nil
}

func parseSourcesList(raw string) ([]string, error) {
	var cleaned []string
	for p := range strings.SplitSeq(raw, ",") {
		if s := strings.TrimSpace(p); s != "" {
			cleaned = append(cleaned, s)
		}
	}
	if len(cleaned) == 0 {
		return nil, core.NewError(core.CodeInvalidArgument, "xai.sources must not be empty (expected web, x)").
			WithProvider(ProviderName)
	}
	return normalizeSources(cleaned)
}
