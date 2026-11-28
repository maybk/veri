package router

import (
	"sync"
	"time"

	"veri/internal/core"
	"veri/internal/spec"
)

type circuitEntry struct {
	failures      int
	degradedUntil time.Time
}

type healthTracker struct {
	mu      sync.Mutex
	entries map[string]circuitEntry
	nowFn   func() time.Time
}

func newHealthTracker() *healthTracker {
	return &healthTracker{
		entries: make(map[string]circuitEntry),
		nowFn:   time.Now,
	}
}

func healthKey(role spec.Role, provider string) string {
	if role == 0 {
		return provider
	}
	return role.String() + "/" + provider
}

func (h *healthTracker) recordSuccess(role spec.Role, provider string) {
	if h == nil || provider == "" {
		return
	}
	h.mu.Lock()
	delete(h.entries, healthKey(role, provider))
	h.mu.Unlock()
}

func (h *healthTracker) recordError(role spec.Role, provider string, se *core.Error) {
	if h == nil || provider == "" || se == nil {
		return
	}
	key := healthKey(role, provider)
	now := h.nowFn()
	h.mu.Lock()
	defer h.mu.Unlock()
	cur := h.entries[key]
	switch se.Code {
	case core.CodeUpstreamTimeout, core.CodeUpstreamUnavailable:
		cur.failures++
		if cur.failures >= defaultCircuitFailureThreshold {
			until := now.Add(defaultCircuitCooldown)
			if until.After(cur.degradedUntil) {
				cur.degradedUntil = until
			}
		}
	case core.CodeInsufficientBalance, core.CodeAuthFailed, core.CodeNotEnabled:
		// 余额/配额耗尽、鉴权失败或服务未开通仅在 keypool 无备用健康 Key 时才透传至路由层，立即短冷却后置以免连续空耗。
		until := now.Add(defaultAccountFailureCooldown)
		if until.After(cur.degradedUntil) {
			cur.degradedUntil = until
		}
	default:
		return
	}
	h.entries[key] = cur
}

func (h *healthTracker) isDegraded(role spec.Role, provider string, now time.Time) bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	cur, ok := h.entries[healthKey(role, provider)]
	h.mu.Unlock()
	return ok && now.Before(cur.degradedUntil)
}

// orderByHealth 在单次持锁快照后以 O(N) 稳定分区将指定角色下处于降级窗口的 Provider 后置，
// 避免并发读写竞态破坏排序比较器的严格弱序不变式。
func orderByHealth[T core.Provider](h *healthTracker, role spec.Role, chain []T) []T {
	if h == nil || len(chain) <= 1 {
		return chain
	}
	now := h.nowFn()
	degraded := make([]bool, len(chain))
	hasHealthy := false
	hasDegraded := false

	h.mu.Lock()
	for i, p := range chain {
		cur, ok := h.entries[healthKey(role, p.Name())]
		if ok && now.Before(cur.degradedUntil) {
			degraded[i] = true
			hasDegraded = true
		} else {
			hasHealthy = true
		}
	}
	h.mu.Unlock()

	if !hasDegraded || !hasHealthy {
		return chain
	}
	out := make([]T, 0, len(chain))
	for i, p := range chain {
		if !degraded[i] {
			out = append(out, p)
		}
	}
	for i, p := range chain {
		if degraded[i] {
			out = append(out, p)
		}
	}
	return out
}
