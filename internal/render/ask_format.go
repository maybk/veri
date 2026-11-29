package render

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"

	"veri/internal/core"
	"veri/internal/spec"
)

// ValidateAskFormat 预校验联网问答输出格式（md / json / jsonl / urls）。
func ValidateAskFormat(format string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", spec.FormatMarkdown, spec.TextFormatMarkdown, spec.FormatJSON, spec.FormatJSONL, spec.FormatURLs:
		return nil
	default:
		return core.NewError(core.CodeInvalidArgument, fmt.Sprintf("unsupported ask output format %q", format)).
			WithMsgKey("err.invalid_format").
			WithParam("format", format).
			WithParam("valid", "md, json, jsonl, urls")
	}
}

// FormatAsk 按 CLI 指定的格式（md / json / jsonl / urls）渲染联网问答响应。
func FormatAsk(env *core.Envelope, format string, pal Palette) (string, error) {
	if err := ValidateAskFormat(format); err != nil {
		return "", err
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", spec.FormatMarkdown, spec.TextFormatMarkdown:
		return formatAskMarkdown(env, pal), nil
	case spec.FormatJSON:
		return MarshalEnvelopeJSON(env)
	case spec.FormatJSONL:
		if env == nil || env.Answer == nil {
			return "", nil
		}
		return formatAskJSONL(env.Answer.Citations)
	default:
		if env == nil || env.Answer == nil {
			return "", nil
		}
		return formatAskURLs(env.Answer.Citations), nil
	}
}

// FormatMCPAskText 生成 MCP web_ask 工具的 content[0].text（固定英文并将外部回答与来源包裹在随机边界不可信标签内）。
func FormatMCPAskText(env *core.Envelope, textFormat string) (string, error) {
	if env == nil {
		return "", nil
	}
	if strings.EqualFold(strings.TrimSpace(textFormat), spec.TextFormatJSON) {
		rawJSON, err := MarshalEnvelopeJSON(env)
		if err != nil {
			return "", err
		}
		if env.OK {
			return WrapUntrusted(strings.TrimSuffix(rawJSON, "\n")), nil
		}
		return rawJSON, nil
	}
	if !env.OK && env.Error != nil {
		return formatMCPErrorText(env.Error), nil
	}
	if env.Answer == nil {
		return "No answer available.", nil
	}

	var inner strings.Builder
	inner.WriteString(strings.TrimRight(env.Answer.Text, "\n"))
	appendAskCitationsPlain(&inner, env.Answer.Citations)

	var headerParts []string
	if prov := activeProvidersLabel(env.Meta.Providers); prov != "" && prov != "none" {
		headerParts = append(headerParts, prov)
	}
	if env.Answer.Model != "" {
		headerParts = append(headerParts, env.Answer.Model)
	}
	if costStr := core.FormatCosts(env.Meta.Cost); costStr != "" {
		headerParts = append(headerParts, costStr)
	}

	var out strings.Builder
	if len(headerParts) > 0 {
		fmt.Fprintf(&out, "Answer for %q (%s):\n\n", env.Query, strings.Join(headerParts, ", "))
	} else {
		fmt.Fprintf(&out, "Answer for %q:\n\n", env.Query)
	}
	out.WriteString(WrapUntrusted(inner.String()))

	if len(env.Meta.Notes) > 0 {
		out.WriteString("\n\nNotes: " + strings.Join(env.Meta.Notes, "; "))
	}
	return out.String(), nil
}

const maxFallbackConsultedSources = 10

func formatAskMarkdown(env *core.Envelope, pal Palette) string {
	if env == nil || env.Answer == nil {
		return ""
	}
	var b strings.Builder
	body := strings.TrimRight(env.Answer.Text, "\n")
	if body != "" {
		b.WriteString(body)
		b.WriteByte('\n')
	}

	cited, consulted := splitAskCitations(env.Answer.Citations)
	switch {
	case len(cited) > 0:
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(pal.Bold("## Sources"))
		b.WriteString("\n\n")
		for _, c := range cited {
			writeAskMarkdownCitation(&b, c, fmt.Sprintf("[%d]", c.Index), "    ", pal)
		}
		if len(consulted) > 0 {
			b.WriteByte('\n')
			b.WriteString(pal.Dim(formatConsultedSummary(consulted, "use --json to inspect all")))
			b.WriteByte('\n')
		}
	case len(consulted) > 0:
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(pal.Bold("## Sources"))
		b.WriteString("\n\n")
		shown := min(len(consulted), maxFallbackConsultedSources)
		for _, c := range consulted[:shown] {
			writeAskMarkdownCitation(&b, c, "-", "  ", pal)
		}
		if len(consulted) > shown {
			b.WriteByte('\n')
			b.WriteString(pal.Dim(formatConsultedSummary(consulted[shown:], "use --json to inspect all")))
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func writeAskMarkdownCitation(b *strings.Builder, c core.Citation, prefix, urlIndent string, pal Palette) {
	title := displayCitationTitle(c)
	line := fmt.Sprintf("%s %s", prefix, pal.Bold(title))
	if meta := formatCitationMeta(c, title); meta != "" {
		line += " " + pal.Dim("— "+meta)
	}
	if c.OutOfScope {
		line += " " + pal.Dim("[out_of_scope]")
	}
	b.WriteString(line)
	b.WriteByte('\n')
	b.WriteString(urlIndent)
	b.WriteString(pal.Cyan(c.URL))
	b.WriteByte('\n')
}

func appendAskCitationsPlain(b *strings.Builder, citations []core.Citation) {
	cited, consulted := splitAskCitations(citations)
	switch {
	case len(cited) > 0:
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("## Sources\n")
		for _, c := range cited {
			writeAskPlainCitation(b, c, fmt.Sprintf("[%d]", c.Index))
		}
		if len(consulted) > 0 {
			b.WriteString("\n\n")
			b.WriteString(formatConsultedSummary(consulted, "see structuredContent for full list"))
		}
	case len(consulted) > 0:
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("## Sources\n")
		shown := min(len(consulted), maxFallbackConsultedSources)
		for _, c := range consulted[:shown] {
			writeAskPlainCitation(b, c, "-")
		}
		if len(consulted) > shown {
			b.WriteString("\n\n")
			b.WriteString(formatConsultedSummary(consulted[shown:], "see structuredContent for full list"))
		}
	}
}

func writeAskPlainCitation(b *strings.Builder, c core.Citation, prefix string) {
	title := displayCitationTitle(c)
	fmt.Fprintf(b, "\n%s %s", prefix, title)
	if meta := formatCitationMeta(c, title); meta != "" {
		b.WriteString(" — " + meta)
	}
	if c.OutOfScope {
		b.WriteString(" [out_of_scope]")
	}
	fmt.Fprintf(b, "\nURL: %s", c.URL)
}

func formatConsultedSummary(consulted []core.Citation, inspectHint string) string {
	outOfScope := 0
	for _, c := range consulted {
		if c.OutOfScope {
			outOfScope++
		}
	}
	noun := "sources"
	if len(consulted) == 1 {
		noun = "source"
	}
	if outOfScope > 0 {
		return fmt.Sprintf("Consulted: %d additional %s (%d out_of_scope; %s).", len(consulted), noun, outOfScope, inspectHint)
	}
	return fmt.Sprintf("Consulted: %d additional %s (%s).", len(consulted), noun, inspectHint)
}

func splitAskCitations(items []core.Citation) (cited, consulted []core.Citation) {
	for _, c := range items {
		if c.Cited {
			cited = append(cited, c)
		} else {
			consulted = append(consulted, c)
		}
	}
	return cited, consulted
}

func displayCitationTitle(c core.Citation) string {
	return displayTitle(c.Title, c.Site, c.URL)
}

func formatCitationMeta(c core.Citation, title string) string {
	var parts []string
	if c.Site != "" && c.Site != title {
		parts = append(parts, c.Site)
	}
	if c.Published != nil {
		parts = append(parts, c.Published.Format("2006-01-02"))
	}
	if c.Source != "" && c.Source != "web" {
		parts = append(parts, c.Source)
	}
	return strings.Join(parts, " · ")
}

func formatAskJSONL(citations []core.Citation) (string, error) {
	var buf bytes.Buffer
	enc := jsontext.NewEncoder(&buf)
	for _, c := range citations {
		if err := json.MarshalEncode(enc, c); err != nil {
			return "", core.WrapError(core.CodeInternal, "failed to encode citation JSONL line", err)
		}
	}
	return buf.String(), nil
}

func formatAskURLs(citations []core.Citation) string {
	if len(citations) == 0 {
		return ""
	}
	cited, consulted := splitAskCitations(citations)
	target := cited
	if len(target) == 0 {
		target = consulted
	}
	var b strings.Builder
	for _, c := range target {
		b.WriteString(c.URL)
		b.WriteByte('\n')
	}
	return b.String()
}
