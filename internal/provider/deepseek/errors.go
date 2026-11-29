package deepseek

import (
	"net/http"

	"veri/internal/core"
	"veri/internal/httpx"
	"veri/internal/llmwire"
)

var deepseekAskErrorHints = llmwire.ErrorHints{
	AuthHint:    "Run `veri key set deepseek` or check DEEPSEEK_API_KEY.",
	PaymentHint: "Check your DeepSeek account balance or switch to another answer provider with `-p`.",
	ModelHint:   "Verify providers.deepseek.ask_model in config.toml.",
}

// classifyError 将 DeepSeek 检索/提取错误响应与 HTTP 状态码映射为统一 core.Error。
func classifyError(status int, _ http.Header, body []byte) *core.Error {
	msg, _ := llmwire.ExtractErrorDetail(body)
	return httpx.ClassifyHTTPErrorWithMessage(ProviderName, status, msg, body)
}

// classifyFetchError 将 DeepSeek 网页提取错误响应映射为统一 core.Error，目标站 404/410 映射为 CodeNotFound。
func classifyFetchError(status int, h http.Header, body []byte) *core.Error {
	se := classifyError(status, h, body)
	if status == http.StatusNotFound || status == http.StatusGone {
		se.Code = core.CodeNotFound
		se.Retryable = false
	}
	return se
}

// classifyAskError 将 DeepSeek 联网问答 HTTP 错误统一委托给 llmwire 标准分类器（覆盖内容审核、鉴权、欠费、限流与 404 模型提示）。
func classifyAskError(status int, _ http.Header, body []byte) *core.Error {
	return llmwire.ClassifyStandardHTTPError(ProviderName, status, body, deepseekAskErrorHints)
}
