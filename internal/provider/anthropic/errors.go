package anthropic

import (
	"net/http"

	"veri/internal/core"
	"veri/internal/llmwire"
	"veri/internal/llmwire/messages"
)

var anthropicErrorHints = llmwire.ErrorHints{
	AuthHint:    "Verify your ANTHROPIC_API_KEY via `veri key set anthropic` or check `providers.anthropic.auth_header` for custom relays.",
	PaymentHint: "Check your endpoint account balance/credits or switch answer provider with `-p`.",
	ModelHint:   "Verify `providers.anthropic.quick_model` / `deep_model` and `base_url` match your endpoint's supported models.",
}

func classifyError(status int, h http.Header, body []byte) *core.Error {
	return messages.ClassifyHTTPError(ProviderName, status, h, body, anthropicErrorHints)
}

func classifyStreamError(code, msg string) *core.Error {
	return messages.ClassifyStreamError(ProviderName, code, msg)
}
