package router

import (
	"fmt"
	"strings"

	"veri/internal/core"
	"veri/internal/spec"
)

// summarizeChainFailure 汇总多源链式失败报告，按错误码确定性优先级选取主错误码，避免链尾瞬态超时掩盖前序明确的目标或凭据错误。
func summarizeChainFailure(prefix string, reports []core.ProviderReport, lastErr *core.Error) *core.Error {
	var failed []string
	var codes []core.Code
	for _, rep := range reports {
		if rep.Status != core.ProviderStatusError && rep.Status != core.ProviderStatusTimeout {
			continue
		}
		detail := string(rep.Status)
		if rep.Error != nil && rep.Error.Code != "" {
			detail = string(rep.Error.Code)
			codes = append(codes, rep.Error.Code)
		}
		failed = append(failed, fmt.Sprintf("%s: %s", rep.Name, detail))
	}
	if len(failed) <= 1 {
		return lastErr
	}

	code := core.MostDecisiveCode(codes)
	if code == "" && lastErr != nil {
		code = lastErr.Code
	}
	if code == "" {
		code = core.CodeInternal
	}

	se := core.NewError(code, fmt.Sprintf("%s (%s)", prefix, strings.Join(failed, "; ")))
	switch code {
	case core.CodeNotFound, core.CodeBlockedByPolicy, core.CodeContentUnavailable:
		// 目标页面自身属性错误使用该错误码的精准默认提示，避免误导用户去排查密钥或配额
		return se
	default:
		return se.WithHint("Run `veri key list` or `veri doctor` to inspect provider credentials, quota, and connectivity.").
			WithHintKey("hint.multi_provider_failed")
	}
}

func noMatchedProviderError(strict bool) *core.Error {
	if strict {
		return core.NewError(core.CodeNoProvider, "no provider matched requested filter capabilities").
			WithHint("Disable strict filter mode or relax filter conditions.").
			WithHintKey("hint.strict_filter_empty")
	}
	return core.NewError(core.CodeNoProvider, "no enabled search provider supports the requested query constraints").
		WithHint("Shorten the query, relax site filters, or enable another general search provider.").
		WithHintKey("hint.provider_capability_mismatch")
}

func noSearchProviderError() *core.Error {
	return core.NewError(core.CodeNoProvider, "no search provider is enabled").
		WithHint("Configure a search provider via `veri key set <provider>` (e.g. deepseek, keenable, exa), or set its API key environment variable.").
		WithI18n("err.no_search_provider", "hint.no_search_provider")
}

func noAnswerProviderError() *core.Error {
	return core.NewError(core.CodeNoProvider, "no answer provider is enabled").
		WithHint("Run `veri key set <provider>` (xai, openai, anthropic) or set its API key environment variable.").
		WithI18n("err.no_answer_provider", "hint.no_answer_provider")
}

func noAnswerProviderWithOptInError(name string) *core.Error {
	canon := canonicalProviderKey(name)
	return core.NewError(core.CodeNoProvider, "no answer provider is enabled").
		WithHint(fmt.Sprintf("Run `veri key set <provider>` (xai, openai, anthropic), or `veri config set providers.%s.ask_enabled true` to enable %s Q&A.", canon, canon)).
		WithI18n("err.no_answer_provider", "hint.no_answer_provider_opt_in").
		WithParam("provider", canon)
}

func answerOptInDisabledError(name string) *core.Error {
	canon := canonicalProviderKey(name)
	return core.NewError(core.CodeNotEnabled, fmt.Sprintf("ask is disabled for %q", canon)).
		WithHint(fmt.Sprintf("Run `veri config set providers.%s.ask_enabled true`, or use xai, openai, or anthropic.", canon)).
		WithI18n("err.answer_provider_opt_in_disabled", "hint.answer_provider_opt_in_disabled").
		WithParam("provider", canon)
}

func noFetchProviderError(strategy core.FetchStrategy) *core.Error {
	return core.NewError(core.CodeNoProvider, fmt.Sprintf("no fetcher available for strategy %q", strategy)).
		WithHint("Run `veri key set <provider>` for a cloud extractor, or use a local-capable strategy with `providers.local.enabled = true`.").
		WithI18n("err.no_fetch_provider", "hint.no_fetch_provider").
		WithParam("strategy", string(strategy))
}

func credentialTargetFor(provider string) string {
	if info, ok := spec.LookupProvider(provider); ok {
		if owner := info.CredentialOwner(); owner != "" {
			return owner
		}
	}
	return provider
}

func requestedProviderUnavailableError(roleLabel, name string) *core.Error {
	canon := canonicalProviderKey(name)
	if roleLabel == "fetch" && canon == spec.ProviderLocal {
		return core.NewError(core.CodeNoProvider, `local extractor "local" is disabled in config`).
			WithHint("Set `providers.local.enabled = true` in config.toml, or choose an enabled cloud extractor.").
			WithI18n("err.requested_local_disabled", "hint.requested_local_disabled")
	}
	cred := credentialTargetFor(canon)
	return core.NewError(core.CodeNoProvider, fmt.Sprintf("%s provider %q is not enabled or has no configured API key", roleLabel, canon)).
		WithHint(fmt.Sprintf("Verify provider status or save its API key via `veri key set %s`.", cred)).
		WithI18n("err.requested_provider_unavailable", "hint.requested_provider_unavailable").
		WithParam("provider", canon).
		WithParam("cred", cred)
}

func requestedProvidersUnavailableError(roleLabel string, names []string) *core.Error {
	if len(names) == 1 {
		return requestedProviderUnavailableError(roleLabel, names[0])
	}
	joined := strings.Join(names, ", ")
	return core.NewError(core.CodeNoProvider, fmt.Sprintf("requested %s provider(s) %s are not enabled or have no configured API key", roleLabel, joined)).
		WithHint("Run `veri providers` to inspect status, or save an API key via `veri key set <provider>`.").
		WithI18n("err.requested_providers_unavailable", "hint.requested_providers_unavailable").
		WithParam("providers", joined)
}
