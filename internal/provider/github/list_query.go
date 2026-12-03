package github

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"veri/internal/core"
	"veri/internal/textnorm"
)

type issueListQuery struct {
	useSearch   bool
	searchQ     string
	displayQ    string
	state       string
	labels      []string
	sort        string
	direction   string
	page        int
	filterLabel string
}

func parseListPage(q url.Values) int {
	raw := strings.TrimSpace(q.Get("page"))
	if raw == "" {
		return 1
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 1
	}
	if n > maxListPageNumber {
		return maxListPageNumber
	}
	return n
}

func parseListState(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "open":
		return "open"
	case "closed":
		return "closed"
	case "all":
		return "all"
	default:
		return "open"
	}
}

func parseCoreSort(raw string, isPR bool) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if isPR {
		switch v {
		case "created", "updated", "popularity", "long-running":
			return v
		}
		return ""
	}
	switch v {
	case "created", "updated", "comments":
		return v
	}
	return ""
}

func parseSearchSort(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "comments", "reactions", "interactions", "created", "updated":
		return v
	default:
		return ""
	}
}

func parseListDirection(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "asc":
		return "asc"
	case "desc":
		return "desc"
	default:
		return ""
	}
}

func parseIssueListQuery(rawQuery, owner, repo string, isPR bool) (issueListQuery, error) {
	q, _ := url.ParseQuery(rawQuery)
	page := parseListPage(q)

	rawSearch := textnorm.CleanInline(q.Get("q"))
	if rawSearch != "" {
		tokens := splitSearchTokens(rawSearch)
		if simplified, ok := trySimplifySearchToCore(tokens, isPR); ok {
			simplified.page = page
			if simplified.sort == "" {
				simplified.sort = parseCoreSort(q.Get("sort"), isPR)
			}
			if simplified.direction == "" {
				simplified.direction = parseListDirection(q.Get("direction"))
			}
			simplified.filterLabel = formatCoreFilterLabel(simplified)
			return simplified, nil
		}

		sanitized := sanitizeSearchTokens(tokens)
		if len(sanitized) > 0 {
			kindToken := "is:issue"
			if isPR {
				kindToken = "is:pr"
			}
			searchQ := fmt.Sprintf("repo:%s/%s %s %s", owner, repo, kindToken, strings.Join(sanitized, " "))
			if textnorm.RuneCount(searchQ) > maxSearchQueryRunes {
				return issueListQuery{}, core.NewError(core.CodeInvalidArgument, "GitHub search query exceeds 256-character limit").WithProvider(ProviderName)
			}
			return issueListQuery{
				useSearch: true,
				searchQ:   searchQ,
				displayQ:  strings.Join(sanitized, " "),
				sort:      parseSearchSort(q.Get("sort")),
				direction: parseListDirection(firstNonEmpty(q.Get("order"), q.Get("direction"))),
				page:      page,
			}, nil
		}
	}

	out := issueListQuery{
		state:     parseListState(q.Get("state")),
		sort:      parseCoreSort(q.Get("sort"), isPR),
		direction: parseListDirection(q.Get("direction")),
		page:      page,
	}
	if !isPR {
		for part := range strings.SplitSeq(q.Get("labels"), ",") {
			if s := strings.TrimSpace(part); s != "" {
				out.labels = append(out.labels, s)
			}
		}
	}
	out.filterLabel = formatCoreFilterLabel(out)
	return out, nil
}

func formatCoreFilterLabel(lq issueListQuery) string {
	parts := []string{"state=" + lq.state}
	if len(lq.labels) > 0 {
		parts = append(parts, "labels="+strings.Join(lq.labels, ","))
	}
	if lq.sort != "" {
		if lq.direction != "" {
			parts = append(parts, fmt.Sprintf("sort=%s:%s", lq.sort, lq.direction))
		} else {
			parts = append(parts, "sort="+lq.sort)
		}
	}
	return strings.Join(parts, ", ")
}

// splitSearchTokens 按空白拆分 GitHub 搜索串，保留带双引号或单引号的完整限定词与短语。
func splitSearchTokens(raw string) []string {
	var tokens []string
	var cur strings.Builder
	var quote rune

	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range raw {
		switch {
		case quote != 0:
			cur.WriteRune(r)
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
			cur.WriteRune(r)
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return tokens
}

// trySimplifySearchToCore 识别可无损映射到 core REST API 的常见网页版筛选条件，避免无谓消耗 10/min 的 Search API 配额。
func trySimplifySearchToCore(tokens []string, isPR bool) (issueListQuery, bool) {
	if len(tokens) == 0 {
		return issueListQuery{}, false
	}
	var out issueListQuery
	stateSet := false

	for _, tok := range tokens {
		low := strings.ToLower(tok)
		switch low {
		case "is:issue", "type:issue":
			if isPR {
				return issueListQuery{}, false
			}
		case "is:pr", "type:pr", "is:pull-request", "type:pull-request":
			if !isPR {
				return issueListQuery{}, false
			}
		case "is:open", "state:open":
			if stateSet && out.state != "open" {
				return issueListQuery{}, false
			}
			out.state = "open"
			stateSet = true
		case "is:closed", "state:closed":
			if stateSet && out.state != "closed" {
				return issueListQuery{}, false
			}
			out.state = "closed"
			stateSet = true
		case "state:all":
			if stateSet && out.state != "all" {
				return issueListQuery{}, false
			}
			out.state = "all"
			stateSet = true
		case "sort:created-desc":
			out.sort, out.direction = "created", "desc"
		case "sort:created-asc":
			out.sort, out.direction = "created", "asc"
		case "sort:updated-desc":
			out.sort, out.direction = "updated", "desc"
		case "sort:updated-asc":
			out.sort, out.direction = "updated", "asc"
		case "sort:comments-desc":
			if isPR {
				return issueListQuery{}, false
			}
			out.sort, out.direction = "comments", "desc"
		case "sort:comments-asc":
			if isPR {
				return issueListQuery{}, false
			}
			out.sort, out.direction = "comments", "asc"
		default:
			if !isPR && strings.HasPrefix(low, "label:") {
				val := strings.TrimSpace(tok[len("label:"):])
				val = unquoteToken(val)
				if val == "" || strings.ContainsAny(val, `,"'`) {
					return issueListQuery{}, false
				}
				out.labels = append(out.labels, val)
				continue
			}
			return issueListQuery{}, false
		}
	}
	if !stateSet {
		out.state = "all"
	}
	return out, true
}

func unquoteToken(s string) string {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// sanitizeSearchTokens 剥离试图覆盖当前仓库或条目类型作用域的限定符，防止跨仓查询越界。
func sanitizeSearchTokens(tokens []string) []string {
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		trimmed := strings.TrimLeft(tok, "-+")
		key, val, hasColon := strings.Cut(trimmed, ":")
		if hasColon {
			lk := strings.ToLower(key)
			lv := strings.ToLower(unquoteToken(val))
			switch lk {
			case "repo", "org", "user", "owner":
				continue
			case "is", "type":
				if lv == "issue" || lv == "pr" || lv == "pull-request" {
					continue
				}
			}
		}
		out = append(out, tok)
	}
	return out
}

// parseLinkPagination 从 GitHub REST API RFC 5988 Link 响应头中提取下一页与末页页码。
func parseLinkPagination(linkHeader string) (nextPage, lastPage int) {
	if strings.TrimSpace(linkHeader) == "" {
		return 0, 0
	}
	for part := range strings.SplitSeq(linkHeader, ",") {
		part = strings.TrimSpace(part)
		openIdx := strings.IndexByte(part, '<')
		closeIdx := strings.IndexByte(part, '>')
		if openIdx < 0 || closeIdx <= openIdx+1 {
			continue
		}
		rawLink := part[openIdx+1 : closeIdx]
		rest := part[closeIdx+1:]
		rel := ""
		for param := range strings.SplitSeq(rest, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "rel") {
				rel = strings.ToLower(unquoteToken(strings.TrimSpace(v)))
				break
			}
		}
		if rel != "next" && rel != "last" {
			continue
		}
		u, err := url.Parse(rawLink)
		if err != nil {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(u.Query().Get("page")))
		if err != nil || n <= 0 {
			continue
		}
		if rel == "next" {
			nextPage = n
		} else {
			lastPage = n
		}
	}
	return nextPage, lastPage
}
