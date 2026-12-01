package responses

import (
	"regexp"
	"strconv"
	"strings"

	"veri/internal/mdscan"
	"veri/internal/urlnorm"
)

var consultedLinkPattern = regexp.MustCompile(`\[[^\]\n]*\]\((https?://[^)\n]+)\)|<(https?://[^>\s]+)>|(https?://[^\s<>\[\]()\x60"']+)`)

// citeConsultedLinks 只将与上游来源匹配的正文链接补为引用，保留普通链接、围栏代码块及行内代码内容。
func citeConsultedLinks(
	text string,
	consulted []string,
	matchKey func(rawURL string) string,
	assign func(string, string) (int, bool),
) string {
	if len(consulted) == 0 || !strings.Contains(text, "http") {
		return text
	}
	urls := make(map[string]string, len(consulted))
	var aliases map[string]string
	for _, rawURL := range consulted {
		if key := urlnorm.Key(rawURL); key != "" {
			if _, exists := urls[key]; !exists {
				urls[key] = rawURL
			}
		}
		if matchKey != nil {
			if alias := strings.TrimSpace(matchKey(rawURL)); alias != "" {
				if aliases == nil {
					aliases = make(map[string]string)
				}
				if _, exists := aliases[alias]; !exists {
					aliases[alias] = rawURL
				}
			}
		}
	}

	lookup := func(rawURL string) string {
		if known := urls[urlnorm.Key(rawURL)]; known != "" {
			return known
		}
		if matchKey != nil && aliases != nil {
			if alias := strings.TrimSpace(matchKey(rawURL)); alias != "" {
				return aliases[alias]
			}
		}
		return ""
	}

	lines := strings.Split(text, "\n")
	var tracker mdscan.Tracker
	for i, line := range lines {
		if tracker.Next(line) != mdscan.KindText || !strings.Contains(line, "http") {
			continue
		}
		lines[i] = replaceOutsideInlineCode(line, func(seg string) string {
			return annotateConsultedSegment(seg, lookup, assign)
		})
	}
	return strings.Join(lines, "\n")
}

func annotateConsultedSegment(seg string, lookup func(string) string, assign func(string, string) (int, bool)) string {
	matches := consultedLinkPattern.FindAllStringSubmatchIndex(seg, -1)
	if len(matches) == 0 {
		return seg
	}
	var out strings.Builder
	out.Grow(len(seg) + len(matches)*4)
	last := 0
	for _, loc := range matches {
		out.WriteString(seg[last:loc[0]])
		match := seg[loc[0]:loc[1]]
		rawURL := ""
		suffix := ""
		switch {
		case loc[2] >= 0:
			rawURL = seg[loc[2]:loc[3]]
		case loc[4] >= 0:
			rawURL = seg[loc[4]:loc[5]]
		case loc[6] >= 0:
			bare := seg[loc[6]:loc[7]]
			rawURL = strings.TrimRight(bare, ".,;:!?\uFF0C\u3002\uFF1B\uFF1A\uFF01\uFF1F")
			suffix = bare[len(rawURL):]
		}
		if known := lookup(rawURL); known != "" {
			if index, ok := assign(known, ""); ok {
				out.WriteString(match[:len(match)-len(suffix)])
				out.WriteByte('[')
				out.WriteString(strconv.Itoa(index))
				out.WriteByte(']')
				out.WriteString(suffix)
				last = loc[1]
				continue
			}
		}
		out.WriteString(match)
		last = loc[1]
	}
	out.WriteString(seg[last:])
	return out.String()
}

// replaceOutsideInlineCode 按 CommonMark 反引号长度配对跳过行内代码跨度，仅对普通文本分片应用替换。
func replaceOutsideInlineCode(line string, fn func(string) string) string {
	if !strings.ContainsRune(line, '`') {
		return fn(line)
	}
	var out strings.Builder
	out.Grow(len(line))
	textStart := 0
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		runEnd := i
		for runEnd < len(line) && line[runEnd] == '`' {
			runEnd++
		}
		tickLen := runEnd - i
		closeEnd := findClosingBackticks(line, runEnd, tickLen)
		if closeEnd < 0 {
			i = runEnd
			continue
		}
		if i > textStart {
			out.WriteString(fn(line[textStart:i]))
		}
		out.WriteString(line[i:closeEnd])
		i = closeEnd
		textStart = closeEnd
	}
	if textStart < len(line) {
		out.WriteString(fn(line[textStart:]))
	}
	return out.String()
}

func findClosingBackticks(s string, from, wantLen int) int {
	for i := from; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		end := i
		for end < len(s) && s[end] == '`' {
			end++
		}
		if end-i == wantLen {
			return end
		}
		i = end
	}
	return -1
}
