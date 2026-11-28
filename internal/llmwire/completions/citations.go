package completions

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"veri/internal/core"
	"veri/internal/llmwire"
	"veri/internal/mdscan"
)

var numericMarkerRe = regexp.MustCompile(`\[(\d+)\]`)

// NormalizeCitations 将 Chat Completions 响应中的 url_citation 注解与顶层 citations 列表统一改写为连续 [N] 编号：
//  1. 优先按 url_citation 码点区间写入标记（落点规则见 llmwire.PlaceCitationMarkers，绝不误删正文）；
//     区间无效但 URL 合法的注解保留为仅查阅来源；
//  2. 无有效区间时回退扫描围栏代码块外的 [[N]](url) 内联链接；
//  3. 上游返回顶层 citations[]（如 Perplexity / OpenRouter 兼容端点）时，在围栏代码块与行内代码之外重映射正文 [k] 编号，
//     其余未直接引用的合法来源作为仅查阅来源收录。
func NormalizeCitations(
	providerName string,
	rawText string,
	annotations []Annotation,
	topCitations []string,
) (string, []core.Citation, []string) {
	idx := llmwire.NewCitationIndex(providerName)
	text, applied := placeURLAnnotations(rawText, annotations, idx)
	if !applied {
		text = llmwire.RewriteInlineLinksOutsideFences(rawText, func(rawURL string) (int, bool) {
			num, ok := idx.Assign(rawURL, "", "", "", "web", nil)
			applied = applied || ok
			return num, ok
		})
	}

	if len(topCitations) > 0 {
		if !applied {
			text = remapTopCitationMarkers(text, topCitations, idx)
		}
		for _, rawURL := range topCitations {
			idx.AddConsulted(rawURL, "", "", "", "web", nil)
		}
	}

	citations, warnings := idx.Finalize()
	return text, citations, warnings
}

// placeURLAnnotations 按正文最终落点顺序为区间有效的 url_citation 分配编号并写入标记；区间无效的注解保留为仅查阅来源。
func placeURLAnnotations(rawText string, annotations []Annotation, idx *llmwire.CitationIndex) (string, bool) {
	if len(annotations) == 0 {
		return rawText, false
	}
	runes := []rune(rawText)
	numRunes := len(runes)
	type placedCitation struct {
		uc  *URLCitation
		pos int
	}
	valid := make([]placedCitation, 0, len(annotations))
	for _, ann := range annotations {
		if ann.Type != "url_citation" || ann.URLCitation == nil {
			continue
		}
		uc := ann.URLCitation
		if uc.StartIndex < 0 || uc.EndIndex <= uc.StartIndex || uc.EndIndex > numRunes {
			idx.AddConsulted(uc.URL, uc.Title, "", "", "web", nil)
			continue
		}
		valid = append(valid, placedCitation{
			uc:  uc,
			pos: llmwire.CitationPlacementPos(runes, uc.StartIndex, uc.EndIndex),
		})
	}
	slices.SortStableFunc(valid, func(a, b placedCitation) int {
		if c := cmp.Compare(a.pos, b.pos); c != 0 {
			return c
		}
		if c := cmp.Compare(a.uc.EndIndex, b.uc.EndIndex); c != 0 {
			return c
		}
		return cmp.Compare(a.uc.StartIndex, b.uc.StartIndex)
	})

	spans := make([]llmwire.CitationSpan, 0, len(valid))
	for _, item := range valid {
		if num, ok := idx.Assign(item.uc.URL, item.uc.Title, "", "", "web", nil); ok {
			spans = append(spans, llmwire.CitationSpan{Start: item.uc.StartIndex, End: item.uc.EndIndex, Index: num})
		}
	}
	if len(spans) == 0 {
		return rawText, false
	}
	return llmwire.PlaceCitationMarkers(rawText, spans), true
}

// remapTopCitationMarkers 在围栏代码块与行内反引号之外，将引用顶层 citations[] 的 [k] 编号校验后重映射为连续 [N]。
func remapTopCitationMarkers(md string, topCitations []string, idx *llmwire.CitationIndex) string {
	if !strings.Contains(md, "[") || len(topCitations) == 0 {
		return md
	}
	lines := strings.Split(md, "\n")
	var fence mdscan.Tracker
	for i, line := range lines {
		if fence.Next(line) != mdscan.KindText || !strings.Contains(line, "[") {
			continue
		}
		lines[i] = remapLineOutsideInlineCode(line, topCitations, idx)
	}
	return strings.Join(lines, "\n")
}

func remapLineOutsideInlineCode(line string, topCitations []string, idx *llmwire.CitationIndex) string {
	var out strings.Builder
	out.Grow(len(line))
	pos := 0
	for pos < len(line) {
		tickIdx := strings.IndexByte(line[pos:], '`')
		if tickIdx < 0 {
			out.WriteString(replaceTopMarkersInSegment(line[pos:], topCitations, idx))
			break
		}
		segEnd := pos + tickIdx
		out.WriteString(replaceTopMarkersInSegment(line[pos:segEnd], topCitations, idx))

		// 按 CommonMark 行内代码规则匹配等长反引号定界符；未闭合时按普通文本保留反引号并继续扫描。
		runLen := 0
		for segEnd+runLen < len(line) && line[segEnd+runLen] == '`' {
			runLen++
		}
		delim := line[segEnd : segEnd+runLen]
		closeRel := strings.Index(line[segEnd+runLen:], delim)
		if closeRel < 0 {
			out.WriteString(delim)
			pos = segEnd + runLen
			continue
		}
		codeEnd := segEnd + runLen + closeRel + runLen
		out.WriteString(line[segEnd:codeEnd])
		pos = codeEnd
	}
	return out.String()
}

func replaceTopMarkersInSegment(seg string, topCitations []string, idx *llmwire.CitationIndex) string {
	if !strings.Contains(seg, "[") {
		return seg
	}
	locs := numericMarkerRe.FindAllStringSubmatchIndex(seg, -1)
	if len(locs) == 0 {
		return seg
	}
	var out strings.Builder
	out.Grow(len(seg))
	cursor := 0
	for _, loc := range locs {
		mStart, mEnd := loc[0], loc[1]
		out.WriteString(seg[cursor:mStart])
		// 跳过 Markdown 链接语法 `[1](url)`，避免破坏合法内联链接。
		if mEnd < len(seg) && seg[mEnd] == '(' {
			out.WriteString(seg[mStart:mEnd])
			cursor = mEnd
			continue
		}
		k, err := strconv.Atoi(seg[loc[2]:loc[3]])
		if err != nil || k < 1 || k > len(topCitations) {
			out.WriteString(seg[mStart:mEnd])
			cursor = mEnd
			continue
		}
		if num, ok := idx.Assign(topCitations[k-1], "", "", "", "web", nil); ok {
			fmt.Fprintf(&out, "[%d]", num)
		}
		cursor = mEnd
	}
	out.WriteString(seg[cursor:])
	return out.String()
}
