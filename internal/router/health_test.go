package router

import (
	"testing"
	"time"

	"veri/internal/core"
	"veri/internal/spec"
)

func TestHealthTrackerRoleIsolation(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	h := newHealthTracker()
	h.nowFn = func() time.Time { return now }

	// RoleAsk 连续超时触发冷却，不得污染同厂商在 RoleSearch 与 RoleFetch 的健康状态。
	timeoutErr := core.NewError(core.CodeUpstreamTimeout, "ask timed out")
	for range defaultCircuitFailureThreshold {
		h.recordError(spec.RoleAsk, spec.ProviderDeepSeek, timeoutErr)
	}
	if !h.isDegraded(spec.RoleAsk, spec.ProviderDeepSeek, now) {
		t.Fatal("expected RoleAsk deepseek to be degraded after threshold failures")
	}
	if h.isDegraded(spec.RoleSearch, spec.ProviderDeepSeek, now) {
		t.Fatal("RoleAsk degradation must not leak into RoleSearch")
	}
	if h.isDegraded(spec.RoleFetch, spec.ProviderDeepSeek, now) {
		t.Fatal("RoleAsk degradation must not leak into RoleFetch")
	}

	// 账号级错误在 RoleAsk 冷却期间也不得反向清除或影响 RoleSearch。
	h.recordSuccess(spec.RoleSearch, spec.ProviderDeepSeek)
	if !h.isDegraded(spec.RoleAsk, spec.ProviderDeepSeek, now) {
		t.Fatal("RoleSearch success must not reset RoleAsk circuit breaker")
	}

	// RoleAsk 自身成功后立即恢复健康。
	h.recordSuccess(spec.RoleAsk, spec.ProviderDeepSeek)
	if h.isDegraded(spec.RoleAsk, spec.ProviderDeepSeek, now) {
		t.Fatal("expected RoleAsk deepseek to recover after success")
	}

	// 冷却窗口过后自动恢复。
	h.recordError(spec.RoleAsk, spec.ProviderDeepSeek, core.NewError(core.CodeInsufficientBalance, "no balance"))
	if !h.isDegraded(spec.RoleAsk, spec.ProviderDeepSeek, now) {
		t.Fatal("expected account failure to degrade immediately")
	}
	if h.isDegraded(spec.RoleAsk, spec.ProviderDeepSeek, now.Add(defaultAccountFailureCooldown+time.Second)) {
		t.Fatal("expected account failure cooldown to expire")
	}
}
