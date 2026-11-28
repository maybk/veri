package xai

import (
	"net/http"

	"veri/internal/core"
	"veri/internal/llmwire"
)

var xaiErrorHints = llmwire.ErrorHints{
	AuthHint:    "Verify your XAI_API_KEY via `veri key set xai`.",
	PaymentHint: "Check your xAI console credits or switch answer provider with `-p`.",
	ModelHint:   "Check providers.xai.quick_model, deep_model, and base_url settings.",
}

func classifyError(status int, _ http.Header, body []byte) *core.Error {
	return llmwire.ClassifyStandardHTTPError(ProviderName, status, body, xaiErrorHints)
}

func classifyStreamError(code, msg string) *core.Error {
	return llmwire.ClassifyStandardStreamError(ProviderName, code, msg)
}
