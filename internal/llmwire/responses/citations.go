package responses

import (
	"cmp"
	"slices"
	"strings"

	"veri/internal/core"
	"veri/internal/llmwire"
)

// NormalizeCitations 将 Responses API 正文中的 url_citation 注解（或回退 [[N]](url) 链接）归一为标准 [N]，
// 合并仅查阅来源并清洗排序；classifySource 可为空（默认按 "web" 标记）。
func NormalizeCitations(
	providerName string,
	rawText string,
	annotations []URLAnnotation,
	consultedURLs []string,
	classifySource func(rawURL string) string,
) (string, []core.Citation, []string) {
	sourceOf := func(rawURL string) string {
		if classifySource != nil {
			if s := strings.TrimSpace(classifySource(rawURL)); s != "" {
				return s
			}
		}
		return "web"
	}

	idx := llmwire.NewCitationIndex(providerName)
	assign := func(rawURL, rawTitle string) (int, bool) {
		return idx.Assign(rawURL, rawTitle, "", "", sourceOf(rawURL), nil)
	}

	normalizedText := rawText
	applied := 0
	if len(annotations) > 0 {
		normalizedText, applied = placeURLAnnotations(rawText, annotations, assign)
	}
	if applied == 0 && strings.Contains(rawText, "]](") {
		normalizedText = llmwire.RewriteInlineLinksOutsideFences(rawText, func(rawURL string) (int, bool) {
			return assign(rawURL, "")
		})
	}
	if applied < len(annotations) {
		for _, a := range annotations {
			if a.Type != "" && a.Type != "url_citation" {
				continue
			}
			if strings.TrimSpace(a.URL) != "" {
				idx.AddConsulted(a.URL, a.Title, "", "", sourceOf(a.URL), nil)
			}
		}
	}

	for _, u := range consultedURLs {
		idx.AddConsulted(u, "", "", "", sourceOf(u), nil)
	}

	citations, warnings := idx.Finalize()
	return normalizedText, citations, warnings
}

// placeURLAnnotations 按正文最终落点顺序为区间有效的 url_citation 分配编号并写入标记（落点规则见 llmwire.PlaceCitationMarkers），返回写入数量。
func placeURLAnnotations(
	rawText string,
	annotations []URLAnnotation,
	assign func(rawURL, title string) (int, bool),
) (string, int) {
	runes := []rune(rawText)
	n := len(runes)
	type placedAnnotation struct {
		ann URLAnnotation
		pos int
	}
	valid := make([]placedAnnotation, 0, len(annotations))
	for _, a := range annotations {
		if a.Type != "" && a.Type != "url_citation" {
			continue
		}
		if a.StartIndex < 0 || a.EndIndex <= a.StartIndex || a.EndIndex > n {
			continue
		}
		valid = append(valid, placedAnnotation{
			ann: a,
			pos: llmwire.CitationPlacementPos(runes, a.StartIndex, a.EndIndex),
		})
	}
	if len(valid) == 0 {
		return rawText, 0
	}
	slices.SortStableFunc(valid, func(a, b placedAnnotation) int {
		if c := cmp.Compare(a.pos, b.pos); c != 0 {
			return c
		}
		if c := cmp.Compare(a.ann.EndIndex, b.ann.EndIndex); c != 0 {
			return c
		}
		return cmp.Compare(a.ann.StartIndex, b.ann.StartIndex)
	})

	spans := make([]llmwire.CitationSpan, 0, len(valid))
	for _, item := range valid {
		if num, ok := assign(item.ann.URL, item.ann.Title); ok {
			spans = append(spans, llmwire.CitationSpan{Start: item.ann.StartIndex, End: item.ann.EndIndex, Index: num})
		}
	}
	if len(spans) == 0 {
		return rawText, 0
	}
	return llmwire.PlaceCitationMarkers(rawText, spans), len(spans)
}
