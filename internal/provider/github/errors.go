package github

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/textnorm"
)

// classifyGitHubError 识别 GitHub API 主/次限流、410 资源关闭与 422 校验明细，并按是否配置令牌返回精准提示。
func classifyGitHubError(status int, headers http.Header, body []byte, hasToken bool) *core.Error {
	var env errorWire
	_ = json.Unmarshal(body, &env)
	msg := formatGitHubErrorMessage(env)

	remaining := strings.TrimSpace(headers.Get("X-RateLimit-Remaining"))
	retryAfter := strings.TrimSpace(headers.Get("Retry-After"))
	resource := strings.ToLower(strings.TrimSpace(headers.Get("X-RateLimit-Resource")))
	lowerMsg := strings.ToLower(msg)

	isRateLimited := status == http.StatusTooManyRequests ||
		(status == http.StatusForbidden && (remaining == "0" || retryAfter != "" || strings.Contains(lowerMsg, "rate limit")))
	if isRateLimited {
		errMsg := "GitHub API rate limit exceeded"
		if resource == "search" {
			errMsg = "GitHub Search API rate limit exceeded"
		}
		hint := "Configure GITHUB_TOKEN to raise the GitHub API rate limit from 60 to 5,000 requests/hour."
		if hasToken {
			hint = "Wait for the GitHub API rate-limit window to reset or add another token to providers.github."
		} else if resource == "search" {
			hint = "Configure GITHUB_TOKEN to raise the GitHub Search API rate limit from 10 to 30 requests/minute."
		}
		return core.NewError(core.CodeRateLimited, errMsg).
			WithProvider(ProviderName).
			WithStatus(status).
			WithHint(hint)
	}

	if status == http.StatusGone {
		goneMsg := msg
		if goneMsg == "" {
			goneMsg = http.StatusText(status)
		}
		return core.NewError(core.CodeContentUnavailable, goneMsg).
			WithProvider(ProviderName).
			WithStatus(status)
	}

	return httpx.ClassifyHTTPErrorWithMessage(ProviderName, status, msg, body)
}

func formatGitHubErrorMessage(env errorWire) string {
	base := textnorm.CleanInline(env.Message)
	for _, item := range env.Errors {
		detail := textnorm.CleanInline(item.Message)
		if detail == "" {
			continue
		}
		if base == "" {
			return detail
		}
		return fmt.Sprintf("%s: %s", base, detail)
	}
	return base
}
