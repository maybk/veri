package deepseek

import (
	"context"
	"net/http"
	"strings"
	"time"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/llmwire"
	"veri/internal/spec"
	"veri/internal/textnorm"
)

// Ask 调用 DeepSeek Chat Completions 服务端联网工具（deepseek_web_search）执行流式综合回答。
func (p *Provider) Ask(ctx context.Context, req *core.AskRequest, sink core.AskSink) (*core.AskOutcome, error) {
	if req == nil || strings.TrimSpace(req.Question) == "" {
		return nil, core.NewError(core.CodeInvalidArgument, "question must not be empty").WithProvider(ProviderName)
	}

	depth := req.Depth
	if depth == "" {
		depth = core.AskDepthQuick
	}

	wireReq := askWireReq{
		Model:  p.answerModel,
		Stream: true,
		Tools:  []askWireTool{{Type: "deepseek_web_search"}},
		Messages: []askWireMessage{
			{Role: "system", Content: llmwire.DefaultWebAnswerSystemPrompt},
			{Role: "latest_reminder", Content: formatLatestReminder(p.now(), req.Question)},
			{Role: "user", Content: req.Question},
		},
	}

	effortOpt := spec.LookupOption(req.Options, spec.OptDeepSeekEffort, spec.OptDeepSeekEffortAlias)
	effort := p.deepEffort
	if effortOpt != "" {
		norm, err := normalizeDeepEffort(effortOpt)
		if err != nil {
			return nil, err
		}
		effort = norm
	}

	var extraWarnings []string
	timeout := p.answerTimeout
	if depth == core.AskDepthDeep {
		wireReq.Thinking = &askWireThinking{Type: "enabled"}
		wireReq.ReasoningEffort = effort
		timeout = p.answerDeepTimeout
	} else {
		// DeepSeek 默认开启思考且 effort=high，quick 模式必须显式关闭思考。
		wireReq.Thinking = &askWireThinking{Type: "disabled"}
		if effortOpt != "" {
			extraWarnings = append(extraWarnings, "deepseek: deepseek.effort only applies with --depth deep; ignored in quick mode")
		}
	}
	if req.Timeout > 0 {
		timeout = req.Timeout
	}

	acc := newAskAccumulator(sink)
	resp, err := p.client.DoStream(ctx, p.askPool, p.askGate, httpx.StreamSpec{
		ProviderName: ProviderName,
		Method:       http.MethodPost,
		URL:          p.baseURL + "/chat/completions",
		Timeout:      timeout,
		AuthHeader:   spec.HeaderAuthorization,
		AuthPrefix:   spec.AuthBearerPrefix,
		Body:         wireReq,
		ClassifyErr:  classifyAskError,
		InspectBody:  llmwire.NonSSEBodyInspector(ProviderName),
	}, acc.onEvent)
	reqID := ""
	if resp != nil {
		reqID = resp.RequestID
	}
	if err != nil {
		return partialAskOutcome(acc, p.answerModel, reqID), err
	}

	model := acc.reducer.Model
	if model == "" {
		model = p.answerModel
	}
	usage := acc.reducer.CoreUsage()

	switch acc.reducer.FinishReason {
	case "content_filter":
		return &core.AskOutcome{
			Usage:     usage,
			Model:     model,
			RequestID: reqID,
		}, core.NewError(core.CodeBlockedByPolicy, "DeepSeek refused to answer due to content safety policy").
			WithProvider(ProviderName).
			WithRetryable(false)
	case "":
		return &core.AskOutcome{
			Usage:     usage,
			Model:     model,
			RequestID: reqID,
		}, core.NewError(core.CodeUpstreamUnavailable, "DeepSeek stream ended prematurely without completion").
			WithProvider(ProviderName)
	}

	rawText := acc.reducer.ContentBuf.String()
	if strings.TrimSpace(rawText) == "" {
		return &core.AskOutcome{
			Usage:     usage,
			Model:     model,
			RequestID: reqID,
		}, core.NewError(core.CodeUpstreamBadResponse, "DeepSeek returned an empty answer").
			WithProvider(ProviderName)
	}

	text, citations, warnings := normalizeAskCitations(
		rawText,
		acc.reducer.Annotations,
		acc.finalToolSteps,
		acc.eventSources,
		acc.eventPages,
	)
	text = textnorm.CleanPlainText(text)
	truncated := acc.reducer.FinishReason == "length"
	if truncated {
		warnings = append(warnings, "deepseek: answer truncated by upstream output token limit")
	}
	warnings = append(warnings, extraWarnings...)

	return &core.AskOutcome{
		Text:      text,
		Citations: citations,
		Usage:     usage,
		Truncated: truncated,
		Model:     model,
		RequestID: reqID,
		Warnings:  warnings,
	}, nil
}

func (p *Provider) now() time.Time {
	if p.nowFn != nil {
		return p.nowFn()
	}
	return time.Now()
}

func partialAskOutcome(acc *askAccumulator, fallbackModel, reqID string) *core.AskOutcome {
	usage := acc.reducer.CoreUsage()
	if usage == nil && reqID == "" {
		return nil
	}
	model := acc.reducer.Model
	if model == "" {
		model = fallbackModel
	}
	return &core.AskOutcome{
		Usage:     usage,
		Model:     model,
		RequestID: reqID,
	}
}
