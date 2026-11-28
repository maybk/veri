package app

import (
	"fmt"
	"strings"

	"veri/internal/config"
	"veri/internal/core"
	"veri/internal/provider/anthropic"
	"veri/internal/provider/openai"
	"veri/internal/provider/xai"
	"veri/internal/spec"
	"veri/internal/textnorm"
)

func buildXAI(loaded *config.Loaded, deps Deps) (core.Provider, ProviderStatus, error) {
	cfg := loaded.Config.Providers.XAI
	cred := loaded.Credentials[spec.ProviderXAI]
	if !cfg.Enabled {
		return nil, disabledByConfigEntry(spec.ProviderXAI, cred.Source, hostFromURL(cfg.BaseURL)), nil
	}
	p, enabled, err := xai.New(xai.Options{
		Keys:              cred.Keys,
		BaseURL:           cfg.BaseURL,
		Sources:           cfg.Sources,
		QuickModel:        cfg.QuickModel,
		DeepModel:         cfg.DeepModel,
		AnswerTimeout:     loaded.Config.Ask.Timeout.Duration,
		AnswerDeepTimeout: loaded.Config.Ask.DeepTimeout.Duration,
		AnswerConcurrency: cfg.AskConcurrency,
		Headers:           loaded.HeadersFor(spec.ProviderXAI),
	}, deps.APIClient)
	if err != nil {
		return nil, ProviderStatus{}, err
	}
	timeout := formatProviderTimeout(loaded.Config.Ask.Timeout.Duration, loaded.Config.Ask.DeepTimeout.Duration)
	sourcesLabel := spec.XAISourceWeb + "," + spec.XAISourceX
	if len(cfg.Sources) > 0 {
		sourcesLabel = strings.Join(cfg.Sources, ",")
	}
	details := fmt.Sprintf("sources=%s, ask_conc=%d", sourcesLabel, effectiveAskConcurrency(cfg.AskConcurrency))
	return p, statusEntry(spec.ProviderXAI, enabled, cred.Source, hostFromURL(cfg.BaseURL), timeout, details), nil
}

func effectiveAskConcurrency(v int) int {
	if v <= 0 {
		return spec.DefaultAnswerConcurrency
	}
	return v
}

func buildOpenAI(loaded *config.Loaded, deps Deps) (core.Provider, ProviderStatus, error) {
	cfg := loaded.Config.Providers.OpenAI
	cred := loaded.Credentials[spec.ProviderOpenAI]
	if !cfg.Enabled {
		return nil, disabledByConfigEntry(spec.ProviderOpenAI, cred.Source, hostFromURL(cfg.BaseURL)), nil
	}
	p, enabled, err := openai.New(openai.Options{
		Keys:              cred.Keys,
		BaseURL:           cfg.BaseURL,
		WireAPI:           cfg.WireAPI,
		AuthHeader:        cfg.AuthHeader,
		WebSearchTool:     cfg.WebSearchTool,
		QuickModel:        cfg.QuickModel,
		DeepModel:         cfg.DeepModel,
		DeepEffort:        cfg.DeepEffort,
		AnswerTimeout:     loaded.Config.Ask.Timeout.Duration,
		AnswerDeepTimeout: loaded.Config.Ask.DeepTimeout.Duration,
		AnswerConcurrency: cfg.AskConcurrency,
		Headers:           loaded.HeadersFor(spec.ProviderOpenAI),
	}, deps.APIClient)
	if err != nil {
		return nil, ProviderStatus{}, err
	}
	timeout := formatProviderTimeout(loaded.Config.Ask.Timeout.Duration, loaded.Config.Ask.DeepTimeout.Duration)
	wireLabel := textnorm.FirstNonEmpty(cfg.WireAPI, openai.DefaultWireAPI)
	details := fmt.Sprintf("wire=%s, ask_conc=%d", wireLabel, effectiveAskConcurrency(cfg.AskConcurrency))
	return p, statusEntry(spec.ProviderOpenAI, enabled, cred.Source, hostFromURL(cfg.BaseURL), timeout, details), nil
}

func buildAnthropic(loaded *config.Loaded, deps Deps) (core.Provider, ProviderStatus, error) {
	cfg := loaded.Config.Providers.Anthropic
	cred := loaded.Credentials[spec.ProviderAnthropic]
	if !cfg.Enabled {
		return nil, disabledByConfigEntry(spec.ProviderAnthropic, cred.Source, hostFromURL(cfg.BaseURL)), nil
	}
	p, enabled, err := anthropic.New(anthropic.Options{
		Keys:               cred.Keys,
		BaseURL:            cfg.BaseURL,
		AuthHeader:         cfg.AuthHeader,
		WebSearchTool:      cfg.WebSearchTool,
		QuickModel:         cfg.QuickModel,
		DeepModel:          cfg.DeepModel,
		MaxUses:            cfg.MaxUses,
		DeepThinkingBudget: cfg.DeepThinkingBudget,
		AnswerTimeout:      loaded.Config.Ask.Timeout.Duration,
		AnswerDeepTimeout:  loaded.Config.Ask.DeepTimeout.Duration,
		AnswerConcurrency:  cfg.AskConcurrency,
		Headers:            loaded.HeadersFor(spec.ProviderAnthropic),
	}, deps.APIClient)
	if err != nil {
		return nil, ProviderStatus{}, err
	}
	timeout := formatProviderTimeout(loaded.Config.Ask.Timeout.Duration, loaded.Config.Ask.DeepTimeout.Duration)
	toolLabel := textnorm.FirstNonEmpty(cfg.WebSearchTool, anthropic.DefaultWebSearchTool)
	details := fmt.Sprintf("tool=%s, ask_conc=%d", toolLabel, effectiveAskConcurrency(cfg.AskConcurrency))
	return p, statusEntry(spec.ProviderAnthropic, enabled, cred.Source, hostFromURL(cfg.BaseURL), timeout, details), nil
}
