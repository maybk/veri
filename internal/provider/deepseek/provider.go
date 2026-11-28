package deepseek

import (
	"fmt"
	"strings"
	"time"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/keypool"
	"veri/internal/spec"
)

// Options 配置 DeepSeek 适配器实例参数（涵盖 Search、Fetch 与独立隔离的 Ask 资源）。
type Options struct {
	Keys              []string
	BaseURL           string
	Timeout           time.Duration
	FetchTimeout      time.Duration
	AnswerTimeout     time.Duration
	AnswerDeepTimeout time.Duration
	Concurrency       int
	AnswerConcurrency int
	QPS               float64
	PriceSearch       string
	PriceFetch        string
	AnswerModel       string
	DeepEffort        string
}

// Provider 同时实现 core.Searcher、core.Fetcher 与 core.Answerer。
// 检索/提取与回答共用密钥集合，但各自持有独立 keypool.Pool 与 httpx.Gate，防止模型侧 429 冻结检索链路。
type Provider struct {
	baseURL           string
	timeout           time.Duration
	fetchTimeout      time.Duration
	answerTimeout     time.Duration
	answerDeepTimeout time.Duration
	answerModel       string
	deepEffort        string
	client            *httpx.Client
	pool              *keypool.Pool
	gate              *httpx.Gate
	askPool           *keypool.Pool
	askGate           *httpx.Gate
	searchCost        *core.Cost
	fetchCost         *core.Cost
	nowFn             func() time.Time
}

// New 构造 DeepSeek Provider；若未配置密钥则返回 (nil, false, nil)。
func New(opts Options, client *httpx.Client) (*Provider, bool, error) {
	pool := keypool.New(opts.Keys...)
	if pool.Size() == 0 {
		return nil, false, nil
	}
	base, err := httpx.ResolveAPIBaseURL(opts.BaseURL, DefaultBaseURL)
	if err != nil {
		return nil, false, err
	}

	sCost, err := core.ParseOptionalPriceSpec(opts.PriceSearch)
	if err != nil {
		return nil, false, err
	}
	fCost, err := core.ParseOptionalPriceSpec(opts.PriceFetch)
	if err != nil {
		return nil, false, err
	}

	effort, err := normalizeDeepEffort(opts.DeepEffort)
	if err != nil {
		return nil, false, err
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultSearchTimeout
	}
	fetchTimeout := opts.FetchTimeout
	if fetchTimeout <= 0 {
		fetchTimeout = DefaultFetchTimeout
	}
	answerTimeout := opts.AnswerTimeout
	if answerTimeout <= 0 {
		answerTimeout = DefaultAnswerTimeout
	}
	answerDeepTimeout := opts.AnswerDeepTimeout
	if answerDeepTimeout <= 0 {
		answerDeepTimeout = DefaultAnswerDeepTimeout
	}
	conc := opts.Concurrency
	if conc <= 0 {
		conc = DefaultConcurrency
	}
	askConc := opts.AnswerConcurrency
	if askConc <= 0 {
		askConc = DefaultAnswerConcurrency
	}
	answerModel := strings.TrimSpace(opts.AnswerModel)
	if answerModel == "" {
		answerModel = DefaultAnswerModel
	}

	return &Provider{
		baseURL:           base,
		timeout:           timeout,
		fetchTimeout:      fetchTimeout,
		answerTimeout:     answerTimeout,
		answerDeepTimeout: answerDeepTimeout,
		answerModel:       answerModel,
		deepEffort:        effort,
		client:            client,
		pool:              pool,
		gate:              httpx.NewGate(conc, opts.QPS),
		askPool:           keypool.New(opts.Keys...),
		askGate:           httpx.NewGate(askConc, 0),
		searchCost:        sCost,
		fetchCost:         fCost,
		nowFn:             time.Now,
	}, true, nil
}

// Name 返回 Provider 唯一标识。
func (p *Provider) Name() string { return ProviderName }

// BaseURL 返回生效的 API 根地址。
func (p *Provider) BaseURL() string { return p.baseURL }

// Capabilities 声明 DeepSeek Search 的原生能力边界。
func (p *Provider) Capabilities() core.Capabilities {
	return core.Capabilities{
		MaxCount:      spec.MaxSearchCount,
		QueryMaxRunes: maxQueryRunes,
		Sites:         core.SiteMulti,
		ExcludeSites:  maxExcludeSites,
		Freshness:     core.TimeAbsolute,
		Lang:          false,
		Content:       core.ContentFree,
		Question:      true,
	}
}

// AnswerCapabilities 声明 DeepSeek 联网回答的原生过滤与引用元数据能力。
// deepseek_web_search 不支持原生域名与时间过滤，但返回的来源携带发布时间供路由层核查。
func (p *Provider) AnswerCapabilities(_ *core.AskRequest) (core.AnswerCaps, error) {
	return core.AnswerCaps{
		Freshness:      core.TimeNone,
		PublishedDates: true,
	}, nil
}

func normalizeDeepEffort(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "":
		return DefaultDeepEffort, nil
	case spec.DeepSeekEffortLow, spec.DeepSeekEffortHigh, spec.DeepSeekEffortMax:
		return v, nil
	default:
		return "", core.NewError(
			core.CodeInvalidArgument,
			fmt.Sprintf("invalid DeepSeek deep_effort %q: expected low, high, or max", raw),
		).WithProvider(ProviderName).WithNoFallback()
	}
}
