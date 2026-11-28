package llmwire

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/spec"
	"veri/internal/textnorm"
)

const maxFallbackErrorRunes = 240

// ErrorHints 允许具体厂商为标准 HTTP 错误补充定向排查提示。
type ErrorHints struct {
	AuthHint    string
	PaymentHint string
	ModelHint   string
}

type genericErrorEnvelope struct {
	Type    string `json:"type,omitempty"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Error   *struct {
		Type    string `json:"type,omitempty"`
		Code    string `json:"code,omitempty"`
		Message string `json:"message,omitempty"`
	} `json:"error,omitempty"`
}

// ExtractErrorDetail 从 OpenAI / Anthropic / 通用平铺错误响应体中提取可读错误消息与错误码，并统一执行单行清洗与长度截断。
func ExtractErrorDetail(body []byte) (msg, code string) {
	var parsed genericErrorEnvelope
	if err := json.Unmarshal(body, &parsed); err == nil {
		if parsed.Error != nil {
			msg = strings.TrimSpace(parsed.Error.Message)
			code = strings.TrimSpace(parsed.Error.Code)
			if code == "" {
				code = strings.TrimSpace(parsed.Error.Type)
			}
		}
		if msg == "" {
			msg = strings.TrimSpace(parsed.Message)
		}
		if code == "" {
			code = strings.TrimSpace(parsed.Code)
		}
	}
	if msg == "" {
		msg = strings.TrimSpace(string(body))
	}
	msg = sanitizeErrorText(msg)
	code = textnorm.CleanInline(textnorm.TruncateRunes(strings.TrimSpace(code), 64))
	return msg, code
}

func sanitizeErrorText(raw string) string {
	return textnorm.CleanInline(textnorm.TruncateRunes(strings.TrimSpace(raw), maxFallbackErrorRunes))
}

// NonSSEBodyInspector 返回供 httpx.StreamSpec.InspectBody 使用的非 SSE 2xx 错误体检查器。
func NonSSEBodyInspector(provider string) httpx.ErrorClassifier {
	return func(status int, _ http.Header, body []byte) *core.Error {
		return InspectNonSSEErrorBody(provider, status, body)
	}
}

// InspectNonSSEErrorBody 解析 HTTP 2xx 但非 SSE 的响应体：仅当存在显式 JSON error 对象时返回分类错误，
// 否则返回 nil 交由 httpx.DoStream 报告非 SSE 协议异常。
func InspectNonSSEErrorBody(provider string, status int, body []byte) *core.Error {
	var parsed genericErrorEnvelope
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.Error == nil {
		return nil
	}
	msg, code := ExtractErrorDetail(body)
	return ClassifyStandardStreamError(provider, code, msg).WithStatus(status)
}

// IsContentSafetyError 判断错误码或错误文本是否属于上游内容安全/合规拒答拦截。
func IsContentSafetyError(lowerCode, lowerMsg string) bool {
	return strings.Contains(lowerCode, "content_filter") ||
		strings.Contains(lowerCode, "safety") ||
		strings.Contains(lowerCode, "moderation") ||
		strings.Contains(lowerMsg, "content policy") ||
		strings.Contains(lowerMsg, "safety policy") ||
		strings.Contains(lowerMsg, "violates our usage") ||
		strings.Contains(lowerMsg, "content exists risk")
}

// ClassifyStandardHTTPError 将常见 LLM HTTP 错误响应映射为统一 core.Error，支持内容审核、鉴权、欠费、限流与 529 过载识别。
func ClassifyStandardHTTPError(provider string, status int, body []byte, hints ErrorHints) *core.Error {
	msg, code := ExtractErrorDetail(body)
	if msg == "" {
		msg = fmt.Sprintf("%s API returned HTTP %d", provider, status)
	}
	lowerMsg := strings.ToLower(msg)
	lowerCode := strings.ToLower(code)

	if IsContentSafetyError(lowerCode, lowerMsg) {
		return core.NewError(core.CodeBlockedByPolicy, msg).
			WithProvider(provider).
			WithStatus(status).
			WithRetryable(false)
	}

	switch status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		if status == http.StatusBadRequest && LooksLikeBillingError(lowerCode, lowerMsg) {
			se := core.NewError(core.CodeInsufficientBalance, msg).
				WithProvider(provider).
				WithStatus(status)
			if hints.PaymentHint != "" {
				se = se.WithHint(hints.PaymentHint)
			}
			return se
		}
		se := core.NewError(core.CodeInvalidArgument, msg).
			WithProvider(provider).
			WithStatus(status)
		if hints.ModelHint != "" && looksLikeModelError(lowerCode, lowerMsg) {
			se = se.WithHint(hints.ModelHint)
		}
		return se
	case http.StatusNotFound:
		se := core.NewError(core.CodeInvalidArgument, msg).
			WithProvider(provider).
			WithStatus(status)
		if hints.ModelHint != "" {
			se = se.WithHint(hints.ModelHint)
		}
		return se
	case http.StatusUnauthorized:
		se := core.NewError(core.CodeAuthFailed, msg).
			WithProvider(provider).
			WithStatus(status)
		if hints.AuthHint != "" {
			se = se.WithHint(hints.AuthHint)
		}
		return se
	case http.StatusPaymentRequired:
		se := core.NewError(core.CodeInsufficientBalance, msg).
			WithProvider(provider).
			WithStatus(status)
		if hints.PaymentHint != "" {
			se = se.WithHint(hints.PaymentHint)
		}
		return se
	case http.StatusForbidden:
		if LooksLikeBillingError(lowerCode, lowerMsg) {
			se := core.NewError(core.CodeInsufficientBalance, msg).
				WithProvider(provider).
				WithStatus(status)
			if hints.PaymentHint != "" {
				se = se.WithHint(hints.PaymentHint)
			}
			return se
		}
		se := core.NewError(core.CodeAuthFailed, msg).
			WithProvider(provider).
			WithStatus(status)
		if hints.AuthHint != "" {
			se = se.WithHint(hints.AuthHint)
		}
		return se
	case http.StatusTooManyRequests:
		if LooksLikeBillingError(lowerCode, lowerMsg) || strings.Contains(lowerMsg, "quota") {
			se := core.NewError(core.CodeInsufficientBalance, msg).
				WithProvider(provider).
				WithStatus(status)
			if hints.PaymentHint != "" {
				se = se.WithHint(hints.PaymentHint)
			}
			return se
		}
		return core.NewError(core.CodeRateLimited, msg).
			WithProvider(provider).
			WithStatus(status).
			WithRetryable(true)
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return core.NewError(core.CodeUpstreamTimeout, msg).
			WithProvider(provider).
			WithStatus(status).
			WithRetryable(true)
	case spec.StatusOverloaded:
		return core.NewError(core.CodeUpstreamUnavailable, msg).
			WithProvider(provider).
			WithStatus(status).
			WithRetryable(true)
	default:
		if status >= 500 {
			return core.NewError(core.CodeUpstreamUnavailable, msg).
				WithProvider(provider).
				WithStatus(status).
				WithRetryable(true)
		}
		return core.NewError(core.CodeUpstreamBadResponse, msg).
			WithProvider(provider).
			WithStatus(status)
	}
}

// ClassifyStandardStreamError 将流内错误事件（code + message）映射为统一 core.Error。
func ClassifyStandardStreamError(provider, code, msg string) *core.Error {
	text := sanitizeErrorText(msg)
	if text == "" {
		text = sanitizeErrorText(code)
	}
	if text == "" {
		text = provider + " stream failed"
	}
	lowerCode := strings.ToLower(strings.TrimSpace(code))
	lowerMsg := strings.ToLower(text)

	switch {
	case IsContentSafetyError(lowerCode, lowerMsg):
		return core.NewError(core.CodeBlockedByPolicy, text).WithProvider(provider).WithRetryable(false)
	case LooksLikeBillingError(lowerCode, lowerMsg):
		return core.NewError(core.CodeInsufficientBalance, text).WithProvider(provider)
	case strings.Contains(lowerCode, "authentication") || strings.Contains(lowerCode, "permission"):
		return core.NewError(core.CodeAuthFailed, text).WithProvider(provider)
	case strings.Contains(lowerCode, "rate_limit") || strings.Contains(lowerMsg, "rate limit"):
		return core.NewError(core.CodeRateLimited, text).WithProvider(provider).WithRetryable(true)
	case strings.Contains(lowerCode, "overloaded") || strings.Contains(lowerMsg, "overloaded"):
		return core.NewError(core.CodeUpstreamUnavailable, text).WithProvider(provider).WithRetryable(true)
	case strings.Contains(lowerCode, "invalid") || strings.Contains(lowerCode, "bad_request"):
		return core.NewError(core.CodeInvalidArgument, text).WithProvider(provider)
	case strings.Contains(lowerCode, "timeout"):
		return core.NewError(core.CodeUpstreamTimeout, text).WithProvider(provider)
	default:
		return core.NewError(core.CodeUpstreamUnavailable, text).WithProvider(provider).WithRetryable(false)
	}
}

// LooksLikeBillingError 判断错误码或消息是否指示账户欠费、额度耗尽或消费限额。
func LooksLikeBillingError(lowerCode, lowerMsg string) bool {
	return strings.Contains(lowerCode, "billing") ||
		strings.Contains(lowerCode, "insufficient") ||
		strings.Contains(lowerMsg, "insufficient") ||
		strings.Contains(lowerMsg, "credit") ||
		strings.Contains(lowerMsg, "balance") ||
		strings.Contains(lowerMsg, "billing") ||
		strings.Contains(lowerMsg, "spend")
}

func looksLikeModelError(lowerCode, lowerMsg string) bool {
	return strings.Contains(lowerCode, "model") ||
		strings.Contains(lowerMsg, "model")
}
