package openai

import (
	"net/http"

	"veri/internal/core"
	"veri/internal/llmwire"
)

var openaiErrorHints = llmwire.ErrorHints{
	AuthHint:    "Check OPENAI_API_KEY or run `veri key set openai` (for Azure APIM set auth_header = \"api-key\").",
	PaymentHint: "Check your OpenAI or relay account balance and quota limits.",
	ModelHint:   "Check providers.openai.base_url, wire_api, quick_model, and deep_model settings.",
}

func classifyError(status int, _ http.Header, body []byte) *core.Error {
	return llmwire.ClassifyStandardHTTPError(ProviderName, status, body, openaiErrorHints)
}

func classifyStreamError(code, msg string) *core.Error {
	return llmwire.ClassifyStandardStreamError(ProviderName, code, msg)
}
