package messages

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"veri/internal/core"
	"veri/internal/llmwire"
	"veri/internal/textnorm"
	"veri/internal/urlnorm"
)

type searchMeta struct {
	url       string
	title     string
	site      string
	snippet   string
	published *time.Time
}

// NormalizeCitations 将 Messages API 多个有序 text 块直接拼接为完整正文，
// 为携带 citations 的文本块在块尾附上不重复的 [N] 角标，并合并 web_search_tool_result 中的元数据与仅查阅来源。
func NormalizeCitations(providerName string, blocks []TextBlock, searchResults []WebSearchResult) (string, []core.Citation, []string) {
	metaByKey, orderedMeta := indexSearchResults(searchResults)
	idx := llmwire.NewCitationIndex(providerName)

	var b strings.Builder
	for i, blk := range blocks {
		text := blk.Text
		if len(blk.Citations) == 0 {
			b.WriteString(text)
			continue
		}

		nums := make([]int, 0, len(blk.Citations))
		for _, loc := range blk.Citations {
			rawURL := strings.TrimSpace(loc.URL)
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
			title := strings.TrimSpace(loc.Title)
			snippet := strings.TrimSpace(loc.CitedText)
			var site string
			var pub *time.Time
			if m, ok := metaByKey[key]; ok {
				if title == "" {
					title = m.title
				}
				site = m.site
				if snippet == "" {
					snippet = m.snippet
				}
				pub = m.published
			}
			num, ok := idx.Assign(cleanURL, title, site, snippet, "web", pub)
			if ok && !slices.Contains(nums, num) {
				nums = append(nums, num)
			}
		}

		if len(nums) == 0 {
			b.WriteString(text)
			continue
		}
		// 兼容端点常在紧邻引用块尾输出尾随空格或换行：
		// 若块尾含换行，先在换行前落位 [N] 再保留换行段（避免角标掉到下一行行首）；
		// 若仅含行内空白，标点前去空格避免 "2026 [1]."，词间则将空格后置到 [N] 之后避免粘连。
		body := strings.TrimRight(text, " \t\r\n")
		trailing := text[len(body):]
		b.WriteString(body)
		for _, num := range nums {
			b.WriteByte('[')
			b.WriteString(strconv.Itoa(num))
			b.WriteByte(']')
		}
		if nlIdx := strings.IndexAny(trailing, "\r\n"); nlIdx >= 0 {
			b.WriteString(trailing[nlIdx:])
		} else if trailing != "" && nextBlockStartsWithWord(blocks[i+1:]) {
			b.WriteByte(' ')
		}
	}

	for _, m := range orderedMeta {
		idx.AddConsulted(m.url, m.title, m.site, m.snippet, "web", m.published)
	}

	citations, warnings := idx.Finalize()
	return b.String(), citations, warnings
}

func nextBlockStartsWithWord(rest []TextBlock) bool {
	for _, blk := range rest {
		if blk.Text == "" {
			continue
		}
		r, size := utf8.DecodeRuneInString(blk.Text)
		if unicode.IsSpace(r) {
			return false
		}
		if strings.ContainsRune(".,;:!?)]}。，；：！？、》）】”’", r) {
			return false
		}
		if r == '"' || r == '\'' {
			// ASCII 引号兼具开/闭语义：后接块尾、空白或闭标点视为闭引号，后接词字符视为开引号并保留空格。
			tail := blk.Text[size:]
			if tail == "" {
				return false
			}
			next, _ := utf8.DecodeRuneInString(tail)
			if unicode.IsSpace(next) || strings.ContainsRune(".,;:!?)]}。，；：！？、》）】”’", next) {
				return false
			}
			return true
		}
		return true
	}
	return false
}

func indexSearchResults(items []WebSearchResult) (map[string]searchMeta, []searchMeta) {
	byKey := make(map[string]searchMeta, len(items))
	ordered := make([]searchMeta, 0, len(items))

	for _, item := range items {
		rawURL := strings.TrimSpace(item.URL)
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
		var site string
		if item.SiteName != nil {
			site = strings.TrimSpace(*item.SiteName)
		}
		var pub *time.Time
		if item.PageAge != nil && strings.TrimSpace(*item.PageAge) != "" {
			pub = textnorm.ParseFlexibleTime(*item.PageAge, time.UTC)
		}
		incoming := searchMeta{
			url:       cleanURL,
			title:     strings.TrimSpace(item.Title),
			site:      site,
			snippet:   strings.TrimSpace(item.Snippet),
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
			continue
		}
		byKey[key] = incoming
		ordered = append(ordered, incoming)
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
