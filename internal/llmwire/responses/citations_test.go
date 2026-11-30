package responses

import (
	"strings"
	"testing"
)

func TestNormalizeCitationsUnicodeReuseAndInlineFenceFallback(t *testing.T) {
	raw := "Go 1.27 正式版新增 `encoding/json/v2`。[[1]](https://go.dev/blog/go1.27?utm_source=xai)[[2]](https://go.dev/doc/go1.27) 并优化性能。[[1]](https://go.dev/blog/go1.27)"
	runes := []rune(raw)
	s1 := 33
	e1 := s1 + len([]rune("[[1]](https://go.dev/blog/go1.27?utm_source=xai)"))
	s2 := e1
	e2 := s2 + len([]rune("[[2]](https://go.dev/doc/go1.27)"))
	s3 := e2 + len([]rune(" 并优化性能。"))
	e3 := len(runes)

	anns := []URLAnnotation{
		{Type: "url_citation", URL: "https://go.dev/blog/go1.27?utm_source=xai", StartIndex: s1, EndIndex: e1, Title: "1"},
		{Type: "url_citation", URL: "https://go.dev/doc/go1.27", StartIndex: s2, EndIndex: e2, Title: "Go 1.27"},
		{Type: "url_citation", URL: "https://go.dev/blog/go1.27", StartIndex: s3, EndIndex: e3, Title: "1"},
		{Type: "other_type", URL: "https://ignored.example", StartIndex: 0, EndIndex: 2},
		{Type: "url_citation", URL: "javascript:alert(1)", StartIndex: 0, EndIndex: 2},
	}
	consulted := []string{
		"https://go.dev/blog/go1.27?utm_source=xai",
		"https://go.dev/doc/devel/release",
	}

	text, cits, warnings := NormalizeCitations("demo", raw, anns, consulted, CitationOptions{})
	if len(warnings) != 1 || !strings.Contains(warnings[0], "unsafe") {
		t.Fatalf("expected 1 unsafe URL warning, got %v", warnings)
	}
	wantText := "Go 1.27 正式版新增 `encoding/json/v2`。[1][2] 并优化性能。[1]"
	if text != wantText {
		t.Fatalf("text = %q, want %q", text, wantText)
	}
	if len(cits) != 3 || !cits[0].Cited || cits[0].Title != "" || cits[1].Title != "Go 1.27" || cits[2].Cited || cits[0].Source != "web" {
		t.Fatalf("unexpected citations: %+v", cits)
	}

	// 回退内联链接解析保留围栏代码块并应用自定义来源分类器。
	rawFallback := "Summary [[1]](https://go.dev/doc/go1.27).\n```\n[[9]](https://example.com/code)\n```\nMore [[2]](https://x.com/golang/status/123)."
	text2, cits2, _ := NormalizeCitations("xai", rawFallback, nil, nil, CitationOptions{
		ClassifySource: func(u string) string {
			if strings.Contains(u, "x.com") {
				return "x"
			}
			return "web"
		},
	})
	want2 := "Summary [1].\n```\n[[9]](https://example.com/code)\n```\nMore [2]."
	if text2 != want2 || len(cits2) != 2 || cits2[1].Source != "x" {
		t.Fatalf("fallback text=%q cits=%+v", text2, cits2)
	}

	// annotations 非空但无有效区间时，仍应回退内联重写并将未应用的合法 URL 保留为 consulted。
	invalidSpanAnns := []URLAnnotation{
		{Type: "url_citation", URL: "https://go.dev/extra", Title: "Extra", StartIndex: 0, EndIndex: 0},
	}
	text3, cits3, _ := NormalizeCitations("xai", "Body [[1]](https://go.dev/doc).", invalidSpanAnns, nil, CitationOptions{})
	if text3 != "Body [1]." || len(cits3) != 2 || !cits3[0].Cited || cits3[0].URL != "https://go.dev/doc" || cits3[1].Cited || cits3[1].URL != "https://go.dev/extra" {
		t.Fatalf("unapplied annotation fallback failed: text=%q cits=%+v", text3, cits3)
	}

	// 回归：整句含链接区间不删正文，外层括号包裹链接自动清理，裸 URL 标题清空。
	sentRaw := "Summary with [Go Docs](https://go.dev/doc) and ([X Post](https://x.com/golang/status/1))."
	sSentEnd := len([]rune("Summary with [Go Docs](https://go.dev/doc)"))
	pStart := len([]rune("Summary with [Go Docs](https://go.dev/doc) and ("))
	pEnd := pStart + len([]rune("[X Post](https://x.com/golang/status/1)"))
	text4, cits4, _ := NormalizeCitations("xai", sentRaw, []URLAnnotation{
		{Type: "url_citation", URL: "https://go.dev/doc", Title: "Go Docs", StartIndex: 0, EndIndex: sSentEnd},
		{Type: "url_citation", URL: "https://x.com/golang/status/1", Title: "https://x.com/golang/status/1", StartIndex: pStart, EndIndex: pEnd},
	}, nil, CitationOptions{})
	want4 := "Summary with [Go Docs](https://go.dev/doc)[1] and [2]."
	if text4 != want4 || len(cits4) != 2 || cits4[1].Title != "" {
		t.Fatalf("responses safe placement/title cleanup failed: text=%q want=%q cits=%+v", text4, want4, cits4)
	}

	// 回归：嵌套区间按正文最终落点编号，内层先于外层，保证 [1] 出现在 [2] 之前。
	nestRaw := "Go 1.27 improves runtime and stdlib."
	text5, cits5, _ := NormalizeCitations("xai", nestRaw, []URLAnnotation{
		{Type: "url_citation", URL: "https://go.dev/doc/outer", Title: "Outer", StartIndex: 0, EndIndex: len([]rune(nestRaw)) - 1},
		{Type: "url_citation", URL: "https://go.dev/doc/inner", Title: "Inner", StartIndex: 0, EndIndex: len([]rune("Go 1.27 improves runtime"))},
	}, nil, CitationOptions{})
	want5 := "Go 1.27 improves runtime[1] and stdlib[2]."
	if text5 != want5 || len(cits5) != 2 || cits5[0].URL != "https://go.dev/doc/inner" || cits5[1].URL != "https://go.dev/doc/outer" {
		t.Fatalf("nested responses ordering failed: text=%q want=%q cits=%+v", text5, want5, cits5)
	}
}

func TestNormalizeCitationsPromotesConsultedLinksInBody(t *testing.T) {
	body := "Go released 1.22 [release notes](https://go.dev/blog/go1.22) and mirror at https://docs.example.org/items/42. https://example.org/unverified. Code: `https://go.dev/blog/go1.22` and ``see `https://go.dev/blog/go1.22` here``"
	consulted := []string{"https://go.dev/blog/go1.22", "https://example.org/i/42"}
	text, citations, _ := NormalizeCitations("demo", body, nil, consulted, CitationOptions{
		MatchKey: func(rawURL string) string {
			if strings.HasSuffix(rawURL, "/42") {
				return "item:42"
			}
			return ""
		},
	})
	if len(citations) != 2 || !citations[0].Cited || !citations[1].Cited ||
		!strings.Contains(text, "[release notes](https://go.dev/blog/go1.22)[1]") ||
		!strings.Contains(text, "https://docs.example.org/items/42[2].") ||
		!strings.Contains(text, "https://example.org/unverified.") ||
		!strings.Contains(text, "`https://go.dev/blog/go1.22`") ||
		!strings.Contains(text, "``see `https://go.dev/blog/go1.22` here``") {
		t.Fatalf("text=%q citations=%+v", text, citations)
	}
}

func TestNormalizeCitationsMatchKeyDedupsAnnotationsAndConsulted(t *testing.T) {
	raw := "First ref [[1]](https://x.com/johncodes/status/2125665125063692373) and alias [[2]](https://x.com/i/status/2125665125063692373)."
	s1 := len([]rune("First ref "))
	e1 := s1 + len([]rune("[[1]](https://x.com/johncodes/status/2125665125063692373)"))
	s2 := e1 + len([]rune(" and alias "))
	e2 := s2 + len([]rune("[[2]](https://x.com/i/status/2125665125063692373)"))

	anns := []URLAnnotation{
		{Type: "url_citation", URL: "https://x.com/johncodes/status/2125665125063692373", StartIndex: s1, EndIndex: e1, Title: "1"},
		{Type: "url_citation", URL: "https://x.com/i/status/2125665125063692373", StartIndex: s2, EndIndex: e2, Title: "2"},
		{Type: "url_citation", URL: "https://x.com/i/web/status/2125665125063692373", StartIndex: 0, EndIndex: 0, Title: "Post Title"},
	}
	consulted := []string{
		"https://x.com/i/status/2125665125063692373?utm_source=xai",
		"https://x.com/i/status/2126377779226956054",
		"https://x.com/hazyhaarlab/status/2126377779226956054",
	}

	aliasKey := func(rawURL string) string {
		_, rest, ok := strings.Cut(rawURL, "/status/")
		if !ok {
			return ""
		}
		id, _, _ := strings.Cut(rest, "?")
		return "xpost:" + strings.TrimSuffix(id, "/")
	}

	text, cits, warnings := NormalizeCitations("xai", raw, anns, consulted, CitationOptions{
		ClassifySource: func(u string) string {
			if strings.Contains(u, "x.com") {
				return "x"
			}
			return "web"
		},
		MatchKey: aliasKey,
	})
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	wantText := "First ref [1] and alias [1]."
	if text != wantText {
		t.Fatalf("text = %q, want %q", text, wantText)
	}
	if len(cits) != 2 {
		t.Fatalf("expected 2 deduplicated citations, got %d: %+v", len(cits), cits)
	}
	if !cits[0].Cited || cits[0].Index != 1 || cits[0].URL != "https://x.com/johncodes/status/2125665125063692373" || cits[0].Title != "Post Title" || cits[0].Source != "x" {
		t.Fatalf("unexpected cited entry: %+v", cits[0])
	}
	if cits[1].Cited || cits[1].Index != 0 || cits[1].URL != "https://x.com/i/status/2126377779226956054" || cits[1].Source != "x" {
		t.Fatalf("unexpected consulted entry: %+v", cits[1])
	}
}
