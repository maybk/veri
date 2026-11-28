package deepseek

import (
	"strings"
	"testing"

	"veri/internal/llmwire/completions"
)

func TestNormalizeAskCitationsMultibyteOverlapAndDedup(t *testing.T) {
	// 文本含中文与 ASCII，验证按 Unicode 码点插入 [N]、同区间多 URL 合并与重复 URL 复用编号。
	rawText := "第一句介绍泛型方法。第二句介绍性能优化。"
	r := []rune(rawText)
	firstEnd := len([]rune("第一句介绍泛型方法。"))
	secondEnd := len(r)

	siteGo := "Go Blog"
	pub := "2026-08-19T16:00:00+00:00"
	steps := []askWireToolStep{{
		Index: 0,
		Calls: []askWireToolCall{{
			Status: "completed",
			Sources: []askWireSource{
				{
					URL:         "https://go.dev/blog/go1.27?trk=share",
					Title:       "Go 1.27 is released",
					Snippet:     "Generic methods and runtime speedups.",
					SiteName:    &siteGo,
					PublishedAt: &pub,
				},
				{
					URL:   "https://go.dev/doc/go1.27",
					Title: "Go 1.27 Release Notes",
				},
				{
					URL:   "https://github.com/golang/go",
					Title: "golang/go",
				},
			},
		}},
	}}

	anns := []completions.Annotation{
		// 越界区间置于前面：不得占用正文编号或导致跳号，降级为 consulted 并记录警告。
		{Type: "url_citation", URLCitation: &completions.URLCitation{URL: "https://example.com/out", Title: "Out", StartIndex: 0, EndIndex: 999}},
		// 故意乱序输入第二句在前，应按 EndIndex 排序保证正文编号严格递增。
		{Type: "url_citation", URLCitation: &completions.URLCitation{URL: "https://go.dev/blog/go1.27", Title: "Go 1.27", StartIndex: firstEnd, EndIndex: secondEnd}},
		{Type: "url_citation", URLCitation: &completions.URLCitation{URL: "https://go.dev/blog/go1.27?utm_source=x", Title: "https://go.dev/blog/go1.27", StartIndex: 0, EndIndex: firstEnd}},
		{Type: "url_citation", URLCitation: &completions.URLCitation{URL: "https://go.dev/doc/go1.27", Title: "Release Notes", StartIndex: 0, EndIndex: firstEnd}},
	}

	gotText, citations, warns := normalizeAskCitations(rawText, anns, steps, nil, nil)
	wantText := "第一句介绍泛型方法。[1][2]第二句介绍性能优化。[1]"
	if gotText != wantText {
		t.Fatalf("normalized text = %q, want %q", gotText, wantText)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "out of range") {
		t.Fatalf("expected 1 out-of-range warning, got %v", warns)
	}
	if len(citations) != 4 {
		t.Fatalf("expected 2 cited + 2 consulted = 4 citations, got %+v", citations)
	}
	if !citations[0].Cited || citations[0].Index != 1 || citations[0].URL != "https://go.dev/blog/go1.27" || citations[0].Title != "Go 1.27 is released" || citations[0].Site != "Go Blog" || citations[0].Published == nil {
		t.Fatalf("unexpected citation[0]: %+v", citations[0])
	}
	if !citations[1].Cited || citations[1].Index != 2 || citations[1].URL != "https://go.dev/doc/go1.27" {
		t.Fatalf("unexpected citation[1]: %+v", citations[1])
	}
	if citations[2].Cited || citations[2].Index != 0 || citations[2].URL != "https://example.com/out" {
		t.Fatalf("out-of-range annotation must downgrade to consulted without index: %+v", citations[2])
	}
	if citations[3].Cited || citations[3].Index != 0 || citations[3].URL != "https://github.com/golang/go" {
		t.Fatalf("expected consulted source last, got %+v", citations[3])
	}
}
