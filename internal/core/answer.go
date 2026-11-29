package core

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"veri/internal/textnorm"
)

// AskDepth 控制综合回答的推理与检索深度。
type AskDepth string

const (
	// AskDepthQuick 快速联网回答（关闭深度思考或限制调用轮数）。
	AskDepthQuick AskDepth = "quick"
	// AskDepthDeep 深度思考与多跳检索回答。
	AskDepthDeep AskDepth = "deep"
)

// ParseAskDepth 解析并校验综合回答深度枚举（空值默认 quick）。
func ParseAskDepth(raw string) (AskDepth, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", string(AskDepthQuick):
		return AskDepthQuick, nil
	case string(AskDepthDeep):
		return AskDepthDeep, nil
	default:
		return "", NewError(CodeInvalidArgument, fmt.Sprintf("invalid ask depth %q: expected quick or deep", raw)).
			WithMsgKey("err.invalid_depth").
			WithParam("depth", strings.TrimSpace(raw))
	}
}

// AskStage 标识综合回答执行过程中的可读阶段。
type AskStage string

const (
	// AskStageSearching 模型正在发起联网或平台搜索。
	AskStageSearching AskStage = "searching"
	// AskStageReading 模型正在打开或查阅指定网页。
	AskStageReading AskStage = "reading"
	// AskStageThinking 模型正在进行深度推理思考。
	AskStageThinking AskStage = "thinking"
	// AskStageAnswering 模型已开始组织最终回答正文。
	AskStageAnswering AskStage = "answering"
)

// AskSink 接收综合回答过程中的阶段进度事件（不推送正文增量）；传 nil 表示调用方不需要进度。
type AskSink interface {
	Progress(stage AskStage, detail string)
}

// AskRequest 定义一次综合回答请求的全部输入参数。
type AskRequest struct {
	Question      string            // 用户问题，1～2000 字符
	Depth         AskDepth          // quick | deep；空值取 ask.depth
	Filters       Filters           // 仅 Sites / ExcludeSites / Freshness 参与；Lang 不参与
	StrictFilters bool              // true 时禁止提示约束，不原生支持即跳过
	Providers     []string          // 显式有序回答源；空则取 ask.providers / ask.providers_global
	MaxChars      int               // 回答正文字符预算，0 表示不限
	Timeout       time.Duration     // 单次总超时覆盖，0 按 Depth 取默认超时
	Options       map[string]string // 厂商专属扩展参数（如 xai.sources=web,x）
}

// Citation 描述综合回答关联的一条来源（含正文已引用与仅查阅两类）。
type Citation struct {
	Index      int        `json:"index" jsonschema:"1-based citation index in answer text (0 if consulted only)"`
	Title      string     `json:"title,omitempty" jsonschema:"Source page title when provided by upstream"`
	URL        string     `json:"url" jsonschema:"Normalized source URL"`
	Site       string     `json:"site,omitempty" jsonschema:"Source site name"`
	Published  *time.Time `json:"published,omitempty" jsonschema:"Published timestamp in UTC RFC 3339"`
	Snippet    string     `json:"snippet,omitempty" jsonschema:"Short excerpt from the source"`
	Source     string     `json:"source,omitempty" jsonschema:"Origin channel such as web or x"`
	Cited      bool       `json:"cited" jsonschema:"True when directly cited in the answer text"`
	OutOfScope bool       `json:"out_of_scope,omitzero" jsonschema:"True when citation violates prompt-level domain or freshness constraints"`
}

// Clone 返回 Citation 的深拷贝。
func (c Citation) Clone() Citation {
	out := c
	if c.Published != nil {
		out.Published = new(*c.Published)
	}
	return out
}

// Usage 记录单次综合回答调用的模型 Token 与服务端工具用量。
type Usage struct {
	InputTokens     int64          `json:"input_tokens" jsonschema:"Prompt / input token count"`
	OutputTokens    int64          `json:"output_tokens" jsonschema:"Completion / output token count"`
	CachedTokens    int64          `json:"cached_tokens,omitzero" jsonschema:"Prompt tokens served from cache"`
	ReasoningTokens int64          `json:"reasoning_tokens,omitzero" jsonschema:"Internal reasoning / thinking token count"`
	ToolCalls       map[string]int `json:"tool_calls,omitempty" jsonschema:"Server-side tool call or fetched item counts"`
}

// Clone 返回 Usage 的深拷贝；nil 时返回 nil。
func (u *Usage) Clone() *Usage {
	if u == nil {
		return nil
	}
	out := *u
	if len(u.ToolCalls) > 0 {
		out.ToolCalls = maps.Clone(u.ToolCalls)
	} else {
		out.ToolCalls = nil
	}
	return &out
}

// HasData 判断 Usage 是否包含任意非零 Token 或工具调用统计。
func (u *Usage) HasData() bool {
	if u == nil {
		return false
	}
	return u.InputTokens > 0 || u.OutputTokens > 0 || u.CachedTokens > 0 || u.ReasoningTokens > 0 || len(u.ToolCalls) > 0
}

// Answer 是输出信封中承载综合回答正文、引用列表与生效模型的领域对象。
type Answer struct {
	Text      string     `json:"text" jsonschema:"Synthesized answer Markdown with normalized [N] citations"`
	Citations []Citation `json:"citations" jsonschema:"Cited and consulted sources"`
	Model     string     `json:"model,omitempty" jsonschema:"Upstream model identifier used to produce the answer"`
}

// Clone 返回 Answer 的深拷贝；nil 时返回 nil。
func (a *Answer) Clone() *Answer {
	if a == nil {
		return nil
	}
	out := *a
	if a.Citations != nil {
		out.Citations = make([]Citation, len(a.Citations))
		for i, c := range a.Citations {
			out.Citations[i] = c.Clone()
		}
	}
	return &out
}

// AskOutcome 是单个 Answerer 执行一次综合回答后的原始产出。
// 与错误同时返回非 nil AskOutcome，表示上游已受理请求；可附带已知用量、费用或追踪 ID。
type AskOutcome struct {
	Text      string
	Citations []Citation
	Usage     *Usage // nil 表示上游未返回或流中断导致用量未知
	Cost      *Cost  // 仅上游返回精确金额或显式配置单价时生成
	Truncated bool   // 上游因输出长度上限截断回答
	Model     string
	RequestID string
	Warnings  []string
}

// AnswerCaps 声明单次请求下 Answerer 对过滤条件与引用发布时间的原生支持能力。
type AnswerCaps struct {
	Sites                        int         // 原生域名白名单上限，0 表示不支持
	ExcludeSites                 int         // 原生域名黑名单上限，0 表示不支持
	SiteExcludeMutuallyExclusive bool        // true 表示不可同时原生传白名单与黑名单
	SitePaths                    bool        // true 表示原生域名过滤支持带路径前缀（如 example.com/blog）
	Freshness                    TimeSupport // 原生时间窗支持程度
	PublishedDates               bool        // 引用是否携带发布时间（决定路由能否核查时间约束）
	FilterHints                  bool        // 非 --strict 下仍透传原始过滤条件，供多渠道适配器按各渠道能力择优原生应用
}

// Answerer 执行单轮联网综合回答并返回可核查的引用列表与用量。
type Answerer interface {
	Provider
	AnswerCapabilities(req *AskRequest) (AnswerCaps, error)
	Ask(ctx context.Context, req *AskRequest, sink AskSink) (*AskOutcome, error)
}

// SanitizeCitations 对综合回答来源执行 http/https 校验、URL 追踪剥离、规范去重合并、隐形字符清洗与稳定排序（已引用在前、仅查阅在后）。
func SanitizeCitations(providerName string, items []Citation, cleanURLFn func(string) string, keyFn func(string) string) ([]Citation, []string) {
	if len(items) == 0 {
		return []Citation{}, nil
	}
	indexByKey := make(map[string]int, len(items))
	out := make([]Citation, 0, len(items))
	var warnings []string

	for i, raw := range items {
		rawURL := strings.TrimSpace(raw.URL)
		if _, err := ValidateTargetURL(rawURL, providerName, 0); err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: dropped citation #%d with invalid or unsafe URL", providerName, i+1))
			continue
		}
		cleanedURL := rawURL
		if cleanURLFn != nil {
			if c := strings.TrimSpace(cleanURLFn(rawURL)); c != "" {
				cleanedURL = c
			}
		}
		dedupKey := cleanedURL
		if keyFn != nil {
			if k := keyFn(cleanedURL); k != "" {
				dedupKey = k
			}
		}

		c := sanitizeSingleCitation(raw, cleanedURL)
		if prevIdx, dup := indexByKey[dedupKey]; dup {
			out[prevIdx] = mergeCitations(out[prevIdx], c)
			continue
		}
		indexByKey[dedupKey] = len(out)
		out = append(out, c)
	}

	slices.SortStableFunc(out, func(a, b Citation) int {
		if a.Cited != b.Cited {
			if a.Cited {
				return -1
			}
			return 1
		}
		if a.Cited {
			return cmp.Compare(a.Index, b.Index)
		}
		return 0
	})
	for i := range out {
		if !out[i].Cited {
			out[i].Index = 0
		}
	}
	return out, warnings
}

func sanitizeSingleCitation(raw Citation, cleanedURL string) Citation {
	c := raw.Clone()
	c.URL = cleanedURL
	if strings.TrimSpace(c.Title) != "" {
		c.Title = textnorm.CleanResultTitle(c.Title)
	} else {
		c.Title = ""
	}
	c.Site = textnorm.CleanInline(c.Site)
	c.Snippet = textnorm.CleanResultSnippet(c.Snippet)
	c.Source = strings.ToLower(strings.TrimSpace(c.Source))
	if c.Published != nil {
		c.Published = new(c.Published.UTC())
	}
	if !c.Cited {
		c.Index = 0
	}
	return c
}

func mergeCitations(base, incoming Citation) Citation {
	if incoming.Cited {
		if !base.Cited || (incoming.Index > 0 && (base.Index <= 0 || incoming.Index < base.Index)) {
			base.Index = incoming.Index
		}
		base.Cited = true
	}
	if base.Title == "" && incoming.Title != "" {
		base.Title = incoming.Title
	}
	if base.Site == "" && incoming.Site != "" {
		base.Site = incoming.Site
	}
	if base.Snippet == "" && incoming.Snippet != "" {
		base.Snippet = incoming.Snippet
	}
	if base.Published == nil && incoming.Published != nil {
		base.Published = new(*incoming.Published)
	}
	if base.Source == "" && incoming.Source != "" {
		base.Source = incoming.Source
	}
	base.OutOfScope = base.OutOfScope || incoming.OutOfScope
	return base
}
