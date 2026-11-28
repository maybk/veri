package router

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"veri/internal/core"
	"veri/internal/spec"
)

// inferProviderFromOptions 检查本次请求的扩展参数是否全部指向同一个承担指定角色的 Provider。
// 仅当存在至少一个属于 role 的厂商专属非空参数且全部匹配项指向同一个 Provider 时返回 ok=true；
// 通用参数（如 fresh）、未知参数、跨角色参数或多厂商混用均返回 ok=false，保持原有路由策略。
func inferProviderFromOptions(opts map[string]string, role spec.Role) (provider string, matchedKeys []string, ok bool) {
	if len(opts) == 0 {
		return "", nil, false
	}
	for _, k := range slices.Sorted(maps.Keys(opts)) {
		if strings.TrimSpace(opts[k]) == "" {
			continue
		}
		owner, found := spec.LookupOptionOwner(k)
		if !found || owner.Role != role {
			continue
		}
		if provider == "" {
			provider = owner.Provider
		} else if owner.Provider != provider {
			return "", nil, false
		}
		matchedKeys = append(matchedKeys, k)
	}
	if provider == "" {
		return "", nil, false
	}
	return provider, matchedKeys, true
}

func inferredProviderDisabledError(roleLabel, provider string, matchedKeys []string) *core.Error {
	credTarget := credentialTargetFor(provider)
	opts := strings.Join(matchedKeys, ", ")
	return core.NewError(
		core.CodeNoProvider,
		fmt.Sprintf("%s provider %q (inferred from option(s) %s) is not enabled or has no configured API key", roleLabel, provider, opts),
	).WithHint(fmt.Sprintf("Save its API key via `veri key set %s`, or remove the provider-specific option.", credTarget)).
		WithI18n("err.inferred_provider_unavailable", "hint.inferred_provider_unavailable").
		WithParam("provider", provider).
		WithParam("options", opts).
		WithParam("cred", credTarget)
}
