package llmwire

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"veri/internal/core"
	"veri/internal/mdscan"
	"veri/internal/urlnorm"
)

// 支持 URL 中包含单层成对括号（如 Wikipedia 条目链接），避免在首个 ')' 处提前截断。
var inlineLinkCitationRe = regexp.MustCompile(`\[\[\d+\]\]\((https?://(?:[^\s()]|\([^\s()]*\))+)\)`)

// singleInlineLinkRe 匹配恰好一个 Markdown 内联链接：链接文字允许一层嵌套方括号（如 [[1]](url)），URL 允许单层成对括号。
var singleInlineLinkRe = regexp.MustCompile(`^\[(?:[^\[\]\n]|\[[^\[\]\n]*\])*\]\(https?://(?:[^\s()]|\([^\s()]*\))+\)$`)

// CitationSpan 描述一处引用标记在正文中的 Unicode 码点半开区间 [Start, End)；Start == End 表示在 End 处零宽插入。
type CitationSpan struct {
	Start int
	End   int
	Index int
}

// CitationIndex 负责安全分配 1-based 引用编号、合并仅查阅来源并避免悬空角标。
// 所有正文引用在分配编号前均先通过 core.ValidateTargetURL 校验，非法或非 http(s) URL 绝不进入编号序列。
type CitationIndex struct {
	providerName string
	matchKey     func(rawURL string) string
	urlToPos     map[string]int
	cited        []core.Citation
	consulted    []core.Citation
	warnings     []string
}

// NewCitationIndex 构造面向指定厂商的引用编号索引器。
func NewCitationIndex(providerName string) *CitationIndex {
	return &CitationIndex{
		providerName: providerName,
		urlToPos:     make(map[string]int),
	}
}

// WithMatchKey 为引用去重注入可选的厂商别名键（须在 Assign / AddConsulted 之前调用）；
// 命中非空别名时按独立别名命名空间合并正文引用与仅查阅来源，未命中时回退规范 URL 键。
func (idx *CitationIndex) WithMatchKey(fn func(rawURL string) string) *CitationIndex {
	if idx == nil {
		return nil
	}
	idx.matchKey = fn
	return idx
}

// Assign 校验 URL 合法性并分配或复用 1-based 正文引用编号；非法 URL 记录告警并返回 (0, false)。
func (idx *CitationIndex) Assign(rawURL, title, site, snippet, source string, published *time.Time) (int, bool) {
	cleaned, key, ok := idx.cleanAndValidate(rawURL, true)
	if !ok {
		return 0, false
	}
	title = cleanCitationTitle(title)
	if pos, exists := idx.urlToPos[key]; exists {
		mergeCitationFields(&idx.cited[pos], title, site, snippet, source, published)
		return idx.cited[pos].Index, true
	}
	num := len(idx.cited) + 1
	idx.urlToPos[key] = len(idx.cited)
	var pubCopy *time.Time
	if published != nil {
		pubCopy = new(*published)
	}
	idx.cited = append(idx.cited, core.Citation{
		Index:     num,
		Title:     strings.TrimSpace(title),
		URL:       cleaned,
		Site:      strings.TrimSpace(site),
		Published: pubCopy,
		Snippet:   strings.TrimSpace(snippet),
		Source:    strings.TrimSpace(source),
		Cited:     true,
	})
	return num, true
}

// AddConsulted 记录模型查阅但尚未确认在正文引用的来源；若同 URL 已被正文引用则仅补全缺失元数据。
func (idx *CitationIndex) AddConsulted(rawURL, title, site, snippet, source string, published *time.Time) {
	cleaned, key, ok := idx.cleanAndValidate(rawURL, false)
	if !ok {
		return
	}
	title = cleanCitationTitle(title)
	if pos, exists := idx.urlToPos[key]; exists {
		mergeCitationFields(&idx.cited[pos], title, site, snippet, source, published)
		return
	}
	var pubCopy *time.Time
	if published != nil {
		pubCopy = new(*published)
	}
	idx.consulted = append(idx.consulted, core.Citation{
		Index:     0,
		Title:     strings.TrimSpace(title),
		URL:       cleaned,
		Site:      strings.TrimSpace(site),
		Published: pubCopy,
		Snippet:   strings.TrimSpace(snippet),
		Source:    strings.TrimSpace(source),
		Cited:     false,
	})
}

// AddWarning 追加与引用处理相关的非致命告警。
func (idx *CitationIndex) AddWarning(w string) {
	if trimmed := strings.TrimSpace(w); trimmed != "" {
		idx.warnings = append(idx.warnings, trimmed)
	}
}

// Finalize 合并已引用与仅查阅来源并经 core.SanitizeCitations 执行最终去重、脱污与排序；
// 合并完成后再为仍缺少 Site 的条目回退 URL 主机名，避免过早填主机名阻塞真实站点名合并。
func (idx *CitationIndex) Finalize() ([]core.Citation, []string) {
	all := make([]core.Citation, 0, len(idx.cited)+len(idx.consulted))
	all = append(all, idx.cited...)
	all = append(all, idx.consulted...)

	cleaned, sanWarns := core.SanitizeCitations(idx.providerName, all, urlnorm.StripTrackingParams, idx.dedupKey)
	for i := range cleaned {
		if cleaned[i].Site == "" {
			cleaned[i].Site = ExtractSiteHost(cleaned[i].URL)
		}
	}
	warnings := make([]string, 0, len(idx.warnings)+len(sanWarns))
	warnings = append(warnings, idx.warnings...)
	warnings = append(warnings, sanWarns...)
	return cleaned, warnings
}

func (idx *CitationIndex) cleanAndValidate(rawURL string, warnInvalid bool) (cleaned, key string, ok bool) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", "", false
	}
	cleaned = strings.TrimSpace(urlnorm.StripTrackingParams(trimmed))
	if cleaned == "" {
		cleaned = trimmed
	}
	if _, err := core.ValidateTargetURL(cleaned, idx.providerName, 0); err != nil {
		if warnInvalid {
			idx.warnings = append(idx.warnings, fmt.Sprintf("%s: skipped citation with invalid or unsafe URL", idx.providerName))
		}
		return "", "", false
	}
	return cleaned, idx.dedupKey(cleaned), true
}

func (idx *CitationIndex) dedupKey(cleaned string) string {
	if idx.matchKey != nil {
		if alias := strings.TrimSpace(idx.matchKey(cleaned)); alias != "" {
			return "alias:" + alias
		}
	}
	if key := urlnorm.Key(cleaned); key != "" {
		return "url:" + key
	}
	return "raw:" + cleaned
}

func mergeCitationFields(dst *core.Citation, title, site, snippet, source string, published *time.Time) {
	if dst.Title == "" && strings.TrimSpace(title) != "" {
		dst.Title = strings.TrimSpace(title)
	}
	if dst.Site == "" && strings.TrimSpace(site) != "" {
		dst.Site = strings.TrimSpace(site)
	}
	if dst.Snippet == "" && strings.TrimSpace(snippet) != "" {
		dst.Snippet = strings.TrimSpace(snippet)
	}
	if dst.Source == "" && strings.TrimSpace(source) != "" {
		dst.Source = strings.TrimSpace(source)
	}
	if dst.Published == nil && published != nil {
		dst.Published = new(*published)
	}
}

// cleanCitationTitle 清理上游回填的无效标题：短纯数字角标（如 Responses API 的 "1"）或整段裸 URL 一律置空，交由渲染层回退站点名。
func cleanCitationTitle(title string) string {
	t := strings.TrimSpace(title)
	if t == "" {
		return ""
	}
	if isNumericCitationLabel(t) || isBareURL(t) {
		return ""
	}
	return t
}

func isNumericCitationLabel(s string) bool {
	if len(s) == 0 || len(s) > 3 {
		return false
	}
	hasNonZero := false
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		if s[i] != '0' {
			hasNonZero = true
		}
	}
	return hasNonZero
}

func isBareURL(s string) bool {
	lower := strings.ToLower(s)
	return (strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) && !strings.ContainsFunc(s, unicode.IsSpace)
}

// ExtractSiteHost 提取 URL 规范主机名并剥离常见 www. 前缀。
func ExtractSiteHost(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return strings.TrimPrefix(host, "www.")
}

type markerEdit struct {
	start int
	end   int // start == end 表示零宽插入
	index int
	order int
}

// CitationPlacementPos 返回注解区间 [start, end) 在正文中最终写入 [N] 的有效码点位置，
// 供各协议在分配 1-based 引用编号前按最终落点稳定排序，避免嵌套或重叠区间导致正文角标逆序。
func CitationPlacementPos(runes []rune, start, end int) int {
	es, _ := resolveSpanEdit(runes, start, end)
	return es
}

// PlaceCitationMarkers 按 Unicode 码点区间把 [N] 标记写入正文，保证不误删正文：
//   - 区间内容（收缩首尾空白后）恰为单个内联链接或裸 URL（允许外包一层括号）时整体替换为 [N]，并一并移除紧包它的一对括号；
//   - 若裸 URL 区间位于 Markdown 链接目标 [Title](url) 内部，则在 ')' 后插入 [N] 而不破坏原链接语法；
//   - 其余区间（整句、整段或零宽区间）一律在区间末尾插入 [N]；
//   - 相互重叠的替换区间仅保留首个，其余退化为插入，确保每个编号都有落点；同一位置不重复写入相同编号。
func PlaceCitationMarkers(rawText string, spans []CitationSpan) string {
	if len(spans) == 0 {
		return rawText
	}
	runes := []rune(rawText)
	edits := planMarkerEdits(runes, spans)
	if len(edits) == 0 {
		return rawText
	}
	return applyMarkerEdits(runes, len(rawText), edits)
}

func resolveSpanEdit(runes []rune, start, end int) (int, int) {
	n := len(runes)
	if start < end {
		// 先向内收缩首尾空白与换行，避免单链接替换吃掉正文词间空格或段落换行。
		ts, te := start, end
		for ts < te && unicode.IsSpace(runes[ts]) {
			ts++
		}
		for te > ts && unicode.IsSpace(runes[te-1]) {
			te--
		}
		if ts < te {
			seg := string(runes[ts:te])
			if isSingleLinkSpan(seg) {
				// 裸 URL 落在 Markdown 链接目标 `[Title](https://...)` 内时，在 `)` 后零宽插入，禁止替换破坏原链接。
				if isBareURL(seg) && ts >= 2 && runes[ts-1] == '(' && runes[ts-2] == ']' && te < n && runes[te] == ')' {
					return te + 1, te + 1
				}
				// 仅当片段本身未外包括号且非 Markdown 链接目标时，才吸收紧贴外层的一对 `(...)`。
				alreadyWrapped := len(seg) >= 2 && seg[0] == '(' && seg[len(seg)-1] == ')'
				inMDLinkTarget := ts >= 2 && runes[ts-2] == ']'
				if !alreadyWrapped && !inMDLinkTarget && ts > 0 && te < n && runes[ts-1] == '(' && runes[te] == ')' {
					ts--
					te++
				}
				return ts, te
			}
		}
	}
	return end, end
}

func planMarkerEdits(runes []rune, spans []CitationSpan) []markerEdit {
	n := len(runes)
	var replaces, inserts []markerEdit
	for i, sp := range spans {
		if sp.Index <= 0 || sp.Start < 0 || sp.End < sp.Start || sp.End > n || sp.End == 0 {
			continue
		}
		es, ee := resolveSpanEdit(runes, sp.Start, sp.End)
		if es < ee {
			replaces = append(replaces, markerEdit{start: es, end: ee, index: sp.Index, order: i})
		} else {
			inserts = append(inserts, markerEdit{start: es, end: ee, index: sp.Index, order: i})
		}
	}

	slices.SortStableFunc(replaces, func(a, b markerEdit) int { return cmp.Compare(a.start, b.start) })
	kept := replaces[:0]
	lastEnd := 0
	for _, r := range replaces {
		if r.start < lastEnd {
			pos := max(r.end, lastEnd)
			inserts = append(inserts, markerEdit{start: pos, end: pos, index: r.index, order: r.order})
			continue
		}
		kept = append(kept, r)
		lastEnd = r.end
	}
	// 落在已保留替换区间内部的插入点顺延至该区间末尾，避免写入已被移除的文本中。
	for i := range inserts {
		for _, r := range kept {
			if inserts[i].start > r.start && inserts[i].start < r.end {
				inserts[i].start, inserts[i].end = r.end, r.end
				break
			}
		}
	}

	edits := append(kept, inserts...)
	slices.SortStableFunc(edits, func(a, b markerEdit) int {
		if c := cmp.Compare(a.start, b.start); c != 0 {
			return c
		}
		// 同一位置的零宽插入属于前文末尾，先于从该位置开始的替换写入。
		if aIns, bIns := a.start == a.end, b.start == b.end; aIns != bIns {
			if aIns {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.order, b.order)
	})
	return edits
}

func applyMarkerEdits(runes []rune, rawLen int, edits []markerEdit) string {
	var b strings.Builder
	b.Grow(rawLen + len(edits)*4)
	cursor := 0
	tailPos := -1
	var tail []int
	for _, e := range edits {
		if e.start > cursor {
			writeRunes(&b, runes[cursor:e.start])
			cursor = e.start
		}
		if cursor != tailPos {
			tailPos = cursor
			tail = tail[:0]
		}
		if !slices.Contains(tail, e.index) {
			tail = append(tail, e.index)
			b.WriteByte('[')
			b.WriteString(strconv.Itoa(e.index))
			b.WriteByte(']')
		}
		if e.end > cursor {
			// 被替换区间已从输出中移除，标记与区间后文直接相邻，沿用同一组去重状态。
			cursor = e.end
			tailPos = cursor
		}
	}
	if cursor < len(runes) {
		writeRunes(&b, runes[cursor:])
	}
	return b.String()
}

func writeRunes(b *strings.Builder, rs []rune) {
	for _, r := range rs {
		b.WriteRune(r)
	}
}

func isSingleLinkSpan(seg string) bool {
	s := strings.TrimSpace(seg)
	if len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return false
	}
	return isBareURL(s) || singleInlineLinkRe.MatchString(s)
}

// RewriteInlineLinksOutsideFences 跳过 Markdown 围栏代码块，将正文中的 [[N]](url) 链接回退归一为 [M]。
func RewriteInlineLinksOutsideFences(rawText string, assign func(rawURL string) (int, bool)) string {
	if !strings.Contains(rawText, "]](") || assign == nil {
		return rawText
	}
	lines := strings.Split(rawText, "\n")
	var tracker mdscan.Tracker
	for i, line := range lines {
		if tracker.Next(line) != mdscan.KindText {
			continue
		}
		if !strings.Contains(line, "]](") {
			continue
		}
		lines[i] = inlineLinkCitationRe.ReplaceAllStringFunc(line, func(match string) string {
			sub := inlineLinkCitationRe.FindStringSubmatch(match)
			if len(sub) < 2 {
				return match
			}
			idx, ok := assign(sub[1])
			if !ok {
				return match
			}
			return fmt.Sprintf("[%d]", idx)
		})
	}
	return strings.Join(lines, "\n")
}
