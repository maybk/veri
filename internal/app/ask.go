package app

import (
	"context"
	"strings"

	"veri/internal/core"
	"veri/internal/spec"
	"veri/internal/textnorm"
)

type scrubbedAskSink struct {
	app  *App
	next core.AskSink
}

func (s scrubbedAskSink) Progress(stage core.AskStage, detail string) {
	if s.next == nil {
		return
	}
	// 先归一清洗（HTML 实体解码与零宽字符剥离）再脱敏，防止上游通过实体或零宽字符拆分的凭据在脱敏后还原。
	s.next.Progress(stage, s.app.ScrubText(textnorm.CleanInline(detail)))
}

func (a *App) wrapAskSink(sink core.AskSink) core.AskSink {
	if sink == nil {
		return nil
	}
	return scrubbedAskSink{app: a, next: sink}
}

// Ask 执行 CLI 单次联网综合回答（受 [ask] / [ask.cli] 开关控制；不落磁盘缓存、不跨请求合并）。
func (a *App) Ask(ctx context.Context, req *core.AskRequest, sink core.AskSink) (*core.Envelope, error) {
	if !a.loaded.Config.Ask.EffectiveCLI() {
		return a.disabledAskResult(req, askCLIDisabledError())
	}
	if a.logger != nil && req != nil {
		a.logger.DebugContext(ctx, "ask_start", "depth", string(req.Depth), "providers", req.Providers)
	}
	env, err := a.cliRouter.Ask(ctx, req, a.wrapAskSink(sink))
	a.scrubEnvelopeSecrets(env)
	err = a.scrubError(err)
	a.logEnvelope("ask", env)
	return env, err
}

// AskMCP 执行 MCP 单次联网综合回答（受 [ask] / [ask.mcp] 开关控制，应用 mcp.ask_max_chars 预算；不缓存、不做 flightGroup 合并，确保每次调用独立收到进度通知）。
func (a *App) AskMCP(ctx context.Context, req *core.AskRequest, sink core.AskSink) (*core.Envelope, error) {
	if !a.loaded.Config.Ask.EffectiveMCP() {
		return a.disabledAskResult(req, askMCPDisabledError())
	}
	a.ensureMCP()
	if a.logger != nil && req != nil {
		a.logger.DebugContext(ctx, "mcp_ask_start", "depth", string(req.Depth), "providers", req.Providers)
	}
	env, err := a.mcpRouter.Ask(ctx, req, a.wrapAskSink(sink))
	a.scrubEnvelopeSecrets(env)
	err = a.scrubError(err)
	a.logEnvelope("mcp.ask", env)
	return env, err
}

func (a *App) disabledAskResult(req *core.AskRequest, se *core.Error) (*core.Envelope, error) {
	query := ""
	if req != nil {
		query = strings.TrimSpace(req.Question)
	}
	safeErr := a.ScrubCoreError(se)
	env := &core.Envelope{
		Schema: spec.SchemaVersion,
		OK:     false,
		Kind:   spec.KindAsk,
		Query:  a.ScrubText(query),
		Meta: core.Meta{
			Strategy:  string(core.StrategyAuto),
			Providers: []core.ProviderReport{},
			Cost:      []core.Cost{},
		},
		Error: safeErr.ToErrorInfo(),
	}
	return env, safeErr
}

func askCLIDisabledError() *core.Error {
	return core.NewError(core.CodeNotEnabled, "CLI `ask` is disabled").
		WithHint("Run `veri config set ask.enabled true` to enable CLI and MCP, or `veri config set ask.cli.enabled true` for CLI only.").
		WithI18n("err.ask_cli_disabled", "hint.ask_cli_disabled")
}

func askMCPDisabledError() *core.Error {
	return core.NewError(core.CodeNotEnabled, "MCP `web_ask` is disabled").
		WithHint("Run `veri config set ask.enabled true` to enable CLI and MCP, or `veri config set ask.mcp.enabled true` for MCP only.").
		WithI18n("err.ask_mcp_disabled", "hint.ask_mcp_disabled")
}
