package mcpserver

import (
	"encoding/json/v2"
	"fmt"
	"strings"

	"veri/internal/core"
	"veri/internal/spec"
)

const minMCPAskMaxChars = 200

// AskInput 定义 web_ask 工具的 JSON 参数结构体（与 CLI ask 能力对等）。
type AskInput struct {
	Question     string            `json:"question"`
	Depth        string            `json:"depth,omitempty"`
	Sites        []string          `json:"sites,omitempty"`
	ExcludeSites []string          `json:"exclude_sites,omitempty"`
	Freshness    string            `json:"freshness,omitempty"`
	Strict       bool              `json:"strict,omitzero"`
	Providers    []string          `json:"providers,omitempty"`
	MaxChars     int               `json:"max_chars,omitzero"`
	TimeoutMS    int               `json:"timeout_ms,omitzero"`
	Options      map[string]string `json:"options,omitempty"`
}

// AskOutput 是 web_ask 工具的专用结构化输出信封（不含 results/page/pages）。
type AskOutput struct {
	Schema string          `json:"schema"`
	OK     bool            `json:"ok"`
	Kind   string          `json:"kind"`
	Query  string          `json:"query,omitempty"`
	Answer *core.Answer    `json:"answer,omitempty"`
	Meta   core.Meta       `json:"meta"`
	Error  *core.ErrorInfo `json:"error,omitempty"`
}

// MarshalJSON 兼容通过标准 encoding/json（v1）序列化 structuredContent 的第三方库，确保 omitzero 规则与 v2 完全一致。
func (a AskOutput) MarshalJSON() ([]byte, error) {
	type alias AskOutput
	return json.Marshal(alias(a))
}

type askSchemaDefaults struct {
	defaultDepth      string
	defaultMaxChars   int
	defaultXAISources []string
}

func toAskOutput(env *core.Envelope) AskOutput {
	if env == nil {
		return AskOutput{
			Schema: spec.SchemaVersion,
			Kind:   spec.KindAsk,
			Meta:   normalizeOutputMeta(core.Meta{}),
		}
	}
	var ans *core.Answer
	if env.Answer != nil {
		ans = env.Answer.Clone()
		if ans.Citations == nil {
			ans.Citations = []core.Citation{}
		}
	}
	return AskOutput{
		Schema: env.Schema,
		OK:     env.OK,
		Kind:   env.Kind,
		Query:  env.Query,
		Answer: ans,
		Meta:   normalizeOutputMeta(env.Meta),
		Error:  env.Error,
	}
}

// buildAskInputSchema 生成 web_ask 的输入 Schema（不写 JSON Schema "default"，避免覆写 config.toml）。
func buildAskInputSchema(def askSchemaDefaults, enabledAnswerers []string) map[string]any {
	effDepth := strings.ToLower(strings.TrimSpace(def.defaultDepth))
	if effDepth == "" {
		effDepth = string(core.AskDepthQuick)
	}
	effMaxChars := def.defaultMaxChars
	if effMaxChars <= 0 {
		effMaxChars = spec.DefaultMCPAskMaxChars
	}
	allAnswerProviders := spec.ProvidersWithRole(spec.RoleAsk)
	enabledHint := enabledListLabel(enabledAnswerers)

	props := map[string]any{
		"question": map[string]any{
			"type":        "string",
			"minLength":   1,
			"maxLength":   spec.MaxAskQuestionRunes,
			"description": fmt.Sprintf("Natural-language question to research and synthesize (1-%d chars).", spec.MaxAskQuestionRunes),
		},
		"depth": map[string]any{
			"type":        "string",
			"enum":        []string{string(core.AskDepthQuick), string(core.AskDepthDeep)},
			"description": fmt.Sprintf("Answer depth: quick (fast) or deep (in-depth reasoning; slower and higher token cost; default from config: %s).", effDepth),
		},
		"sites": map[string]any{
			"type":        "array",
			"maxItems":    maxDomainFilters,
			"items":       map[string]any{"type": "string"},
			"description": "Restrict web sources to these domains.",
		},
		"exclude_sites": map[string]any{
			"type":        "array",
			"maxItems":    maxDomainFilters,
			"items":       map[string]any{"type": "string"},
			"description": "Exclude these domains from web sources.",
		},
		"freshness": map[string]any{
			"type":        "string",
			"description": freshnessParamDescription,
		},
		"strict": map[string]any{
			"type":        "boolean",
			"description": "Disallow prompt-level filter constraints; skip answer providers lacking native support for the passed filters.",
		},
		"max_chars": map[string]any{
			"type":        "integer",
			"minimum":     minMCPAskMaxChars,
			"maximum":     maxFetchMaxChars,
			"description": fmt.Sprintf("Maximum answer text characters returned (citations are always preserved; default from config: %d).", effMaxChars),
		},
		"timeout_ms": map[string]any{
			"type":        "integer",
			"minimum":     minTimeoutMS,
			"maximum":     spec.MaxMCPAskTimeoutMS,
			"description": "Optional overall timeout in milliseconds (supports long deep-research runs).",
		},
		"options": map[string]any{
			"type":                 "object",
			"additionalProperties": map[string]any{"type": "string"},
			"description":          askOptionsDescription(enabledAnswerers, def.defaultXAISources),
		},
		"providers": map[string]any{
			"type":        "array",
			"minItems":    1,
			"items":       map[string]any{"type": "string", "enum": allAnswerProviders},
			"description": fmt.Sprintf("Explicitly select answer provider(s) in order; omit for automatic language-aware failover; a single entry disables fallback (enabled: %s).", enabledHint),
		},
	}

	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"question"},
		"properties":           props,
	}
}

func askOptionsDescription(enabledAnswerers, defaultXAISources []string) string {
	xaiDefault := spec.XAISourceWeb + "," + spec.XAISourceX
	if len(defaultXAISources) > 0 {
		xaiDefault = strings.Join(defaultXAISources, ",")
	}
	catalog := []providerOptionEntry{
		{
			provider: spec.ProviderDeepSeek,
			items: []string{
				fmt.Sprintf("%q [%s|%s|%s]", spec.OptDeepSeekEffort, spec.DeepSeekEffortLow, spec.DeepSeekEffortHigh, spec.DeepSeekEffortMax),
			},
		},
		{
			provider: spec.ProviderXAI,
			items: []string{
				fmt.Sprintf("%q [%s|%s|%s,%s; default %s]", spec.OptXAISources, spec.XAISourceWeb, spec.XAISourceX, spec.XAISourceWeb, spec.XAISourceX, xaiDefault),
				fmt.Sprintf("%q [X handles, max %d; narrows to %s]", spec.OptXAIHandles, spec.MaxXAIHandleFilters, spec.XAISourceX),
				fmt.Sprintf("%q [X handles, max %d; auto-enables %s]", spec.OptXAIExcludeHandles, spec.MaxXAIHandleFilters, spec.XAISourceX),
				fmt.Sprintf("%q [1-%d]", spec.OptXAIMaxTurns, spec.MaxXAIMaxTurns),
			},
		},
		{
			provider: spec.ProviderOpenAI,
			items: []string{
				fmt.Sprintf("%q [%s|%s|%s|%s, responses]", spec.OptOpenAIEffort, spec.OpenAIEffortNone, spec.OpenAIEffortLow, spec.OpenAIEffortMedium, spec.OpenAIEffortHigh),
				fmt.Sprintf("%q [%s|%s|%s]", spec.OptOpenAISearchContext, spec.OpenAISearchContextLow, spec.OpenAISearchContextMedium, spec.OpenAISearchContextHigh),
			},
		},
		{
			provider: spec.ProviderAnthropic,
			items: []string{
				fmt.Sprintf("%q [1-%d]", spec.OptAnthropicMaxUses, spec.MaxAnthropicWebSearchUses),
			},
		},
	}
	return formatOptionsDescription("answer provider", "an answer provider", catalog, enabledAnswerers)
}

// buildAskOutputSchema 构造 web_ask 专用紧凑 JSON Schema 2020-12（通过 $defs 去重并包含 Citation / Answer）。
func buildAskOutputSchema() map[string]any {
	defs := sharedOutputDefs()
	defs["Citation"] = map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"index", "url", "cited"},
		"properties": map[string]any{
			"index":        map[string]any{"type": "integer"},
			"title":        map[string]any{"type": "string"},
			"url":          map[string]any{"type": "string"},
			"site":         map[string]any{"type": "string"},
			"published":    map[string]any{"type": "string"},
			"snippet":      map[string]any{"type": "string"},
			"source":       map[string]any{"type": "string"},
			"cited":        map[string]any{"type": "boolean"},
			"out_of_scope": map[string]any{"type": "boolean"},
		},
	}
	defs["Answer"] = map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"text", "citations"},
		"properties": map[string]any{
			"text":      map[string]any{"type": "string"},
			"citations": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/Citation"}},
			"model":     map[string]any{"type": "string"},
		},
	}

	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"schema", "ok", "kind", "meta"},
		"$defs":                defs,
		"properties": map[string]any{
			"schema": map[string]any{"type": "string"},
			"ok":     map[string]any{"type": "boolean"},
			"kind":   map[string]any{"type": "string"},
			"query":  map[string]any{"type": "string"},
			"answer": map[string]any{"$ref": "#/$defs/Answer"},
			"meta":   map[string]any{"$ref": "#/$defs/Meta"},
			"error":  map[string]any{"$ref": "#/$defs/ErrorInfo"},
		},
	}
}
