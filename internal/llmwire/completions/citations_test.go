package completions

import (
	"strings"
	"testing"
)

func TestNormalizeCitationsInlineReplacePhraseInsertAndTopCitations(t *testing.T) {
	// 1. 混合形态：Markdown 链接区间替换为 [1]，普通正文短语区间在其末端插入 [2]（绝不删除正文）。
	raw := "Go 1.27 新增特性 ([Go Blog](https://go.dev/blog/go1.27?utm_source=oa)) 并优化了垃圾回收。"
	link := "([Go Blog](https://go.dev/blog/go1.27?utm_source=oa))"
	linkStart := len([]rune("Go 1.27 新增特性 "))
	linkEnd := linkStart + len([]rune(link))
	phraseStart := linkEnd + len([]rune(" 并优化了"))
	phraseEnd := phraseStart + len([]rune("垃圾回收"))

	anns := []Annotation{
		{Type: "url_citation", URLCitation: &URLCitation{URL: "https://go.dev/blog/go1.27?utm_source=oa", Title: "Go Blog", StartIndex: linkStart, EndIndex: linkEnd}},
		{Type: "url_citation", URLCitation: &URLCitation{URL: "https://go.dev/doc/gc", Title: "GC Guide", StartIndex: phraseStart, EndIndex: phraseEnd}},
		{Type: "url_citation", URLCitation: &URLCitation{URL: "javascript:alert(1)", Title: "Bad", StartIndex: 0, EndIndex: 2}},
	}
	gotText, cits, warns := NormalizeCitations("openai", raw, anns, []string{"https://go.dev/extra"})
	wantText := "Go 1.27 新增特性 [1] 并优化了垃圾回收[2]。"
	if gotText != wantText {
		t.Fatalf("gotText = %q, want %q", gotText, wantText)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "unsafe") {
		t.Fatalf("expected 1 unsafe URL warning, got %v", warns)
	}
	if len(cits) != 3 || !cits[0].Cited || cits[0].Title != "Go Blog" || !cits[1].Cited || cits[2].Cited || cits[2].URL != "https://go.dev/extra" {
		t.Fatalf("unexpected citations: %+v", cits)
	}

	// 2. Perplexity 风格顶层 citations[] 重映射（跳过围栏代码块、行内代码、Markdown 链接与非法 URL，连续编号）。
	rawTop := "See [2] and [3] and [1], keep `arr[2]` and [2](https://keep.example).\n```\narr[2]\n```"
	top := []string{"javascript:alert(1)", "https://a.example/doc", "https://b.example/doc", "https://c.example/unused"}
	gotTop, topCits, topWarns := NormalizeCitations("openai", rawTop, nil, top)
	wantTop := "See [1] and [2] and , keep `arr[2]` and [2](https://keep.example).\n```\narr[2]\n```"
	if gotTop != wantTop {
		t.Fatalf("gotTop = %q, want %q", gotTop, wantTop)
	}
	if len(topWarns) == 0 {
		t.Fatalf("expected unsafe URL warning for javascript: entry")
	}
	if len(topCits) != 3 || !topCits[0].Cited || topCits[0].URL != "https://a.example/doc" || !topCits[1].Cited || topCits[2].Cited {
		t.Fatalf("unexpected top citations: %+v", topCits)
	}

	// 3. OpenAI 风格 span 仅包住 [Title](url) 而外层紧包孤立括号时自动清理，避免残留 `([1])`；同时保留越界注解为 consulted。
	parenRaw := "Release ([Go Docs](https://go.dev/doc))."
	pStart := len([]rune("Release ("))
	pEnd := pStart + len([]rune("[Go Docs](https://go.dev/doc)"))
	parenAnns := []Annotation{
		{Type: "url_citation", URLCitation: &URLCitation{URL: "https://go.dev/doc", Title: "Go Docs", StartIndex: pStart, EndIndex: pEnd}},
		{Type: "url_citation", URLCitation: &URLCitation{URL: "https://go.dev/oob", Title: "OOB", StartIndex: 0, EndIndex: 999}},
	}
	gotParen, parenCits, _ := NormalizeCitations("openai", parenRaw, parenAnns, nil)
	if gotParen != "Release [1]." || len(parenCits) != 2 || !parenCits[0].Cited || parenCits[1].Cited || parenCits[1].URL != "https://go.dev/oob" {
		t.Fatalf("unexpected paren cleanup / oob consulted: text=%q cits=%+v", gotParen, parenCits)
	}

	// 4. 无有效 span 的注解回退内联改写，并保留未应用 URL 为 consulted。
	unapplied := []Annotation{{Type: "url_citation", URLCitation: &URLCitation{URL: "https://go.dev/consulted", Title: "Consulted"}}}
	gotFallback, fbCits, _ := NormalizeCitations("openai", "Read [[1]](https://go.dev/doc).", unapplied, nil)
	if gotFallback != "Read [1]." || len(fbCits) != 2 || !fbCits[0].Cited || fbCits[1].Cited || fbCits[1].URL != "https://go.dev/consulted" {
		t.Fatalf("unexpected fallback: text=%q cits=%+v", gotFallback, fbCits)
	}

	// 5. 回归：整句 span 内嵌 Markdown 链接时不得删除正文，而应在句末追加 [1]；裸 URL 标题应清空。
	sentRaw := "See [Go Blog](https://go.dev/blog/go1.27) for full details."
	sentAnns := []Annotation{
		{Type: "url_citation", URLCitation: &URLCitation{URL: "https://go.dev/blog/go1.27", Title: "https://go.dev/blog/go1.27", StartIndex: 0, EndIndex: len([]rune(sentRaw)) - 1}},
	}
	gotSent, sentCits, _ := NormalizeCitations("openai", sentRaw, sentAnns, nil)
	if gotSent != "See [Go Blog](https://go.dev/blog/go1.27) for full details[1]." || len(sentCits) != 1 || sentCits[0].Title != "" {
		t.Fatalf("sentence span with link corrupted: text=%q cits=%+v", gotSent, sentCits)
	}

	// 6. 回归：嵌套区间（整句含子区间或内联链接）按最终落点递增编号，绝不出现 [2] 在 [1] 之前。
	nestRaw := "Go 1.27 ships [json/v2](https://pkg.go.dev/encoding/json/v2) and faster GC."
	innerS := len([]rune("Go 1.27 ships "))
	innerE := innerS + len([]rune("[json/v2](https://pkg.go.dev/encoding/json/v2)"))
	gotNest, nestCits, _ := NormalizeCitations("openai", nestRaw, []Annotation{
		{Type: "url_citation", URLCitation: &URLCitation{URL: "https://go.dev/doc/go1.27", Title: "Release", StartIndex: 0, EndIndex: len([]rune(nestRaw)) - 1}},
		{Type: "url_citation", URLCitation: &URLCitation{URL: "https://pkg.go.dev/encoding/json/v2", Title: "json/v2", StartIndex: innerS, EndIndex: innerE}},
	}, nil)
	wantNest := "Go 1.27 ships [1] and faster GC[2]."
	if gotNest != wantNest || len(nestCits) != 2 || nestCits[0].URL != "https://pkg.go.dev/encoding/json/v2" || nestCits[1].URL != "https://go.dev/doc/go1.27" {
		t.Fatalf("nested span ordering broken: text=%q want=%q cits=%+v", gotNest, wantNest, nestCits)
	}
}
