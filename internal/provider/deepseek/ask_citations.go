package deepseek

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"veri/internal/core"
	"veri/internal/llmwire"
	"veri/internal/llmwire/completions"
	"veri/internal/textnorm"
	"veri/internal/urlnorm"
)

type sourceMeta struct {
	url       string
	title     string
	site      string
	snippet   string
	published *time.Time
}

// normalizeAskCitations 将 DeepSeek 末包注解按 Unicode 码点区间在句末注入 [N] 角标，
// 分配编号前强制通过 URL 合法性校验避免残留悬空角标，并从工具调用结果回填标题、站点、摘要与发布时间。
func normalizeAskCitations(
	rawText string,
	annotations []completions.Annotation,
	steps []askWireToolStep,
	fallbackSources []askWireSource,
	fallbackPages []askWirePage,
) (string, []core.Citation, []string) {
	metaByKey, consulted := indexToolSources(steps, fallbackSources, fallbackPages)
	numRunes := utf8.RuneCountInString(rawText)
	idx := llmwire.NewCitationIndex(ProviderName)
	type resolvedAnn struct {
		cleanURL string
		title    string
		site     string
		snippet  string
		pub      *time.Time
		startIdx int
		endIdx   int
	}
	valid := make([]resolvedAnn, 0, len(annotations))
	for _, ann := range annotations {
		if ann.Type != "url_citation" || ann.URLCitation == nil {
			continue
		}
		rawURL := strings.TrimSpace(ann.URLCitation.URL)
		if rawURL == "" {
			continue
		}
		cleanURL := strings.TrimSpace(urlnorm.StripTrackingParams(rawURL))
		if cleanURL == "" {
			cleanURL = rawURL
		}
		key := urlnorm.Key(cleanURL)
		if key == "" {
			key = cleanURL
		}

		// 标题未知时 DeepSeek 可能回填 URL 本身，由 CitationIndex 统一清理；工具结果中的真实标题优先。
		title := ann.URLCitation.Title
		var site, snippet string
		var pub *time.Time
		if m, ok := metaByKey[key]; ok {
			if m.title != "" {
				title = m.title
			}
			site = m.site
			snippet = m.snippet
			pub = m.published
		}

		endIdx := ann.URLCitation.EndIndex
		if endIdx <= 0 || endIdx > numRunes {
			idx.AddWarning(fmt.Sprintf("deepseek: citation span [%d,%d) out of range (text runes=%d)", ann.URLCitation.StartIndex, endIdx, numRunes))
			idx.AddConsulted(cleanURL, title, site, snippet, "web", pub)
			continue
		}
		valid = append(valid, resolvedAnn{
			cleanURL: cleanURL,
			title:    title,
			site:     site,
			snippet:  snippet,
			pub:      pub,
			startIdx: ann.URLCitation.StartIndex,
			endIdx:   endIdx,
		})
	}
	slices.SortStableFunc(valid, func(a, b resolvedAnn) int {
		if c := cmp.Compare(a.endIdx, b.endIdx); c != 0 {
			return c
		}
		return cmp.Compare(a.startIdx, b.startIdx)
	})

	spans := make([]llmwire.CitationSpan, 0, len(valid))
	for _, item := range valid {
		num, ok := idx.Assign(item.cleanURL, item.title, item.site, item.snippet, "web", item.pub)
		if !ok {
			continue
		}
		// DeepSeek 注解区间覆盖整句正文，统一以零宽区间在句末插入角标。
		spans = append(spans, llmwire.CitationSpan{Start: item.endIdx, End: item.endIdx, Index: num})
	}

	normalizedText := llmwire.PlaceCitationMarkers(rawText, spans)
	for _, m := range consulted {
		idx.AddConsulted(m.url, m.title, m.site, m.snippet, "web", m.published)
	}
	citations, warnings := idx.Finalize()
	return normalizedText, citations, warnings
}

func indexToolSources(
	steps []askWireToolStep,
	fallbackSources []askWireSource,
	fallbackPages []askWirePage,
) (map[string]sourceMeta, []sourceMeta) {
	byKey := make(map[string]sourceMeta)
	var ordered []sourceMeta

	addMeta := func(rawURL, title, site, snippet string, pubRaw *string) {
		trimmed := strings.TrimSpace(rawURL)
		if trimmed == "" {
			return
		}
		cleanURL := strings.TrimSpace(urlnorm.StripTrackingParams(trimmed))
		if cleanURL == "" {
			cleanURL = trimmed
		}
		key := urlnorm.Key(cleanURL)
		if key == "" {
			key = cleanURL
		}
		var pub *time.Time
		if pubRaw != nil && strings.TrimSpace(*pubRaw) != "" {
			pub = textnorm.ParseFlexibleTime(*pubRaw, time.UTC)
		}
		incoming := sourceMeta{
			url:       cleanURL,
			title:     strings.TrimSpace(title),
			site:      strings.TrimSpace(site),
			snippet:   strings.TrimSpace(snippet),
			published: pub,
		}
		if prev, exists := byKey[key]; exists {
			if prev.title == "" {
				prev.title = incoming.title
			}
			if prev.site == "" {
				prev.site = incoming.site
			}
			if prev.snippet == "" {
				prev.snippet = incoming.snippet
			}
			if prev.published == nil {
				prev.published = incoming.published
			}
			byKey[key] = prev
			return
		}
		byKey[key] = incoming
		ordered = append(ordered, incoming)
	}

	ingestSource := func(s askWireSource) {
		var site string
		if s.SiteName != nil {
			site = *s.SiteName
		}
		addMeta(s.URL, s.Title, site, s.Snippet, s.PublishedAt)
	}
	ingestPage := func(p askWirePage) {
		addMeta(p.URL, p.Title, "", "", p.PublishedAt)
	}

	if len(steps) > 0 {
		for _, st := range steps {
			for _, c := range st.Calls {
				for _, s := range c.Sources {
					ingestSource(s)
				}
				if c.Page != nil {
					ingestPage(*c.Page)
				}
			}
		}
	} else {
		for _, s := range fallbackSources {
			ingestSource(s)
		}
		for _, p := range fallbackPages {
			ingestPage(p)
		}
	}

	for i := range ordered {
		key := urlnorm.Key(ordered[i].url)
		if key == "" {
			key = ordered[i].url
		}
		if merged, ok := byKey[key]; ok {
			ordered[i] = merged
		}
	}
	return byKey, ordered
}
