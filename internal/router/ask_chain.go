package router

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"veri/internal/core"
	"veri/internal/spec"
)

func (r *Router) selectAskChain(req *core.AskRequest) ([]core.Answerer, core.Strategy, []string, error) {
	strategy := core.StrategyAuto
	if len(req.Providers) == 1 {
		strategy = core.StrategySingle
	}
	explicit := len(req.Providers) > 0
	var (
		chain []core.Answerer
		notes []string
		err   error
	)
	if explicit {
		chain, err = r.resolveAnswerers(req.Providers, len(req.Providers) == 1)
		if err != nil {
			return nil, strategy, nil, err
		}
	} else if target, keys, ok := inferProviderFromOptions(req.Options, spec.RoleAsk); ok {
		a, enabled := r.answerers[canonicalProviderKey(target)]
		if !enabled {
			if r.isAnswerOptInDisabled(target) {
				return nil, strategy, nil, answerOptInDisabledError(target)
			}
			return nil, strategy, nil, inferredProviderDisabledError("answer", target, keys)
		}
		strategy = core.StrategySingle
		chain = []core.Answerer{a}
		notes = []string{fmt.Sprintf("auto-routed to %s based on option(s): %s", target, strings.Join(keys, ", "))}
		return chain, strategy, notes, nil
	} else if len(r.opts.AnswerProvidersGlobal) > 0 && isNonChineseQuery(req.Question, nil) {
		chain, _ = r.resolveAnswerers(r.opts.AnswerProvidersGlobal, false)
		if len(chain) == 0 {
			chain, _ = r.resolveAnswerers(r.opts.AnswerProviders, false)
		}
	} else {
		chain, _ = r.resolveAnswerers(r.opts.AnswerProviders, false)
	}

	if len(chain) == 0 {
		if explicit {
			return nil, strategy, nil, requestedProvidersUnavailableError("answer", req.Providers)
		}
		return nil, strategy, nil, r.noAnswerProviderErr()
	}
	if !explicit {
		chain = orderByHealth(r.health, spec.RoleAsk, chain)
	}
	return chain, strategy, notes, nil
}

func (r *Router) resolveAnswerers(names []string, strictSingle bool) ([]core.Answerer, error) {
	var chain []core.Answerer
	seen := make(map[string]struct{}, len(names))
	for _, rawName := range names {
		name := canonicalProviderKey(rawName)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		if a, ok := r.answerers[name]; ok {
			chain = append(chain, a)
			continue
		}
		if strictSingle {
			if r.isAnswerOptInDisabled(name) {
				return nil, answerOptInDisabledError(name)
			}
			return nil, requestedProviderUnavailableError("answer", name)
		}
	}
	return chain, nil
}

func (r *Router) isAnswerOptInDisabled(name string) bool {
	canon := canonicalProviderKey(name)
	if _, active := r.answerers[canon]; active {
		return false
	}
	info, ok := spec.LookupProvider(canon)
	if !ok || !info.Roles.Has(spec.RoleAsk) {
		return false
	}
	if _, ok := r.searchers[canon]; ok {
		return true
	}
	_, ok = r.fetchers[canon]
	return ok
}

func (r *Router) firstOptInDisabledAnswerer() string {
	for _, raw := range r.opts.AnswerProviders {
		if r.isAnswerOptInDisabled(raw) {
			return canonicalProviderKey(raw)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.searchers)) {
		if r.isAnswerOptInDisabled(name) {
			return name
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.fetchers)) {
		if r.isAnswerOptInDisabled(name) {
			return name
		}
	}
	return ""
}

func (r *Router) noAnswerProviderErr() *core.Error {
	if p := r.firstOptInDisabledAnswerer(); p != "" {
		return noAnswerProviderWithOptInError(p)
	}
	return noAnswerProviderError()
}
