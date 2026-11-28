package messages

import (
	"net/http"
	"strings"

	"veri/internal/core"
	"veri/internal/llmwire"
)

// ClassifyHTTPError 将 Anthropic Messages API HTTP 错误响应（含 529 overloaded_error）映射为统一 core.Error。
func ClassifyHTTPError(provider string, status int, _ http.Header, body []byte, hints llmwire.ErrorHints) *core.Error {
	msg, code := llmwire.ExtractErrorDetail(body)
	lowerCode := strings.ToLower(code)
	switch lowerCode {
	case "overloaded_error":
		if msg == "" {
			msg = "upstream overloaded"
		}
		return core.NewError(core.CodeUpstreamUnavailable, msg).
			WithProvider(provider).
			WithStatus(status).
			WithRetryable(true)
	case "rate_limit_error":
		if msg == "" {
			msg = "rate limit exceeded"
		}
		return core.NewError(core.CodeRateLimited, msg).
			WithProvider(provider).
			WithStatus(status).
			WithRetryable(true)
	case "authentication_error", "permission_error":
		if lowerCode == "permission_error" && llmwire.LooksLikeBillingError(lowerCode, strings.ToLower(msg)) {
			se := core.NewError(core.CodeInsufficientBalance, msg).
				WithProvider(provider).
				WithStatus(status)
			if hints.PaymentHint != "" {
				se = se.WithHint(hints.PaymentHint)
			}
			return se
		}
		if msg == "" {
			msg = "authentication failed"
		}
		se := core.NewError(core.CodeAuthFailed, msg).
			WithProvider(provider).
			WithStatus(status)
		if hints.AuthHint != "" {
			se = se.WithHint(hints.AuthHint)
		}
		return se
	case "not_found_error":
		if msg == "" {
			msg = "endpoint or model not found"
		}
		se := core.NewError(core.CodeInvalidArgument, msg).
			WithProvider(provider).
			WithStatus(status)
		if hints.ModelHint != "" {
			se = se.WithHint(hints.ModelHint)
		}
		return se
	}
	return llmwire.ClassifyStandardHTTPError(provider, status, body, hints)
}

// ClassifyStreamError 将 Anthropic Messages API SSE event: error 载荷映射为统一 core.Error。
func ClassifyStreamError(provider, errType, msg string) *core.Error {
	return llmwire.ClassifyStandardStreamError(provider, errType, msg)
}
