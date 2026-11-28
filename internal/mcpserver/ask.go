package mcpserver

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"veri/internal/app"
	"veri/internal/core"
	"veri/internal/render"
	"veri/internal/spec"
)

type mcpAskProgressSink struct {
	ctx     context.Context
	session *mcp.ServerSession
	token   any
	step    atomic.Int64
}

func newMCPAskProgressSink(ctx context.Context, req *mcp.CallToolRequest) core.AskSink {
	if req == nil || req.Session == nil || req.Params == nil {
		return nil
	}
	token := req.Params.GetProgressToken()
	if token == nil {
		return nil
	}
	return &mcpAskProgressSink{
		ctx:     ctx,
		session: req.Session,
		token:   token,
	}
}

const maxMCPProgressDetailRunes = 120

func (s *mcpAskProgressSink) Progress(stage core.AskStage, detail string) {
	if s == nil || s.session == nil || s.ctx == nil || s.ctx.Err() != nil {
		return
	}
	step := s.step.Add(1)
	msg := string(stage)
	if trimmed := strings.TrimSpace(detail); trimmed != "" {
		if runes := []rune(trimmed); len(runes) > maxMCPProgressDetailRunes {
			trimmed = string(runes[:maxMCPProgressDetailRunes]) + "…"
		}
		msg += ": " + trimmed
	}
	_ = s.session.NotifyProgress(s.ctx, &mcp.ProgressNotificationParams{
		ProgressToken: s.token,
		Progress:      float64(step),
		Message:       msg,
	})
}

func handleWebAsk(
	ctx context.Context,
	callReq *mcp.CallToolRequest,
	application *app.App,
	textFormat string,
	in AskInput,
) (res *mcp.CallToolResult, out AskOutput, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			res, out, retErr = buildAskErrorResult(application, in.Question, textFormat, recoveredCoreError(application, r))
		}
	}()

	var depth core.AskDepth
	if strings.TrimSpace(in.Depth) != "" {
		var dErr error
		depth, dErr = core.ParseAskDepth(in.Depth)
		if dErr != nil {
			return buildAskErrorResult(application, in.Question, textFormat, core.AsError(dErr))
		}
	}
	fresh, fErr := core.ParseFreshness(in.Freshness, time.Now())
	if fErr != nil {
		return buildAskErrorResult(application, in.Question, textFormat, core.AsError(fErr))
	}
	providers, pErr := validateMCPProviders(in.Providers, spec.RoleAsk)
	if pErr != nil {
		return buildAskErrorResult(application, in.Question, textFormat, pErr)
	}

	timeout, tErr := parseMCPTimeoutMS(in.TimeoutMS, spec.MaxMCPAskTimeoutMS)
	if tErr != nil {
		return buildAskErrorResult(application, in.Question, textFormat, tErr)
	}

	req := &core.AskRequest{
		Question:      in.Question,
		Depth:         depth,
		StrictFilters: in.Strict,
		Providers:     providers,
		MaxChars:      in.MaxChars,
		Timeout:       timeout,
		Options:       in.Options,
		Filters: core.Filters{
			Sites:        in.Sites,
			ExcludeSites: in.ExcludeSites,
			Freshness:    fresh,
		},
	}

	sink := newMCPAskProgressSink(ctx, callReq)
	env, _ := application.AskMCP(ctx, req, sink)
	if env == nil {
		env = buildErrorEnvelope(application, spec.KindAsk, in.Question, core.NewError(core.CodeInternal, "unexpected nil ask envelope"))
	}

	text, err := render.FormatMCPAskText(env, textFormat)
	if err != nil {
		return nil, AskOutput{}, err
	}
	return buildToolCallResult(env.OK, toAskOutput(env), text)
}

func buildAskErrorResult(application *app.App, query, textFormat string, se *core.Error) (*mcp.CallToolResult, AskOutput, error) {
	env := buildErrorEnvelope(application, spec.KindAsk, query, se)
	txt, _ := render.FormatMCPAskText(env, textFormat)
	return buildToolCallResult(env.OK, toAskOutput(env), txt)
}
