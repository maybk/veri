package github

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"veri/internal/core"
	"veri/internal/textnorm"
)

var markdownLinkEscaper = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`)

func renderIssueListOutcome(origURL string, rt parsedRoute, items []issueWire, meta listPageMeta, reqID string, noStore bool) *core.FetchOutcome {
	var b strings.Builder
	writeListHeader(&b, fmt.Sprintf("%s/%s Issues", rt.owner, rt.repo), rt, meta)
	b.WriteString("\n## Items\n\n")

	if len(items) == 0 {
		if meta.allFilteredAsPRs && meta.nextPage > 0 {
			nextURL := buildNextPageURL(origURL, meta.nextPage)
			fmt.Fprintf(&b, "_(No issues on this API page — all returned entries were pull requests; fetch `%s` to continue.)_", nextURL)
		} else {
			b.WriteString("_(No matching issues.)_")
		}
	} else {
		for _, it := range items {
			fallback := fmt.Sprintf("https://github.com/%s/%s/issues/%d", url.PathEscape(rt.owner), url.PathEscape(rt.repo), it.Number)
			link := safeItemURL(it.HTMLURL, fallback)
			title := escapeLinkText(it.Title)
			var details []string
			if code := inlineCode(it.State); code != "" {
				details = append(details, code)
			}
			if author := textnorm.CleanInline(it.User.Login); author != "" {
				details = append(details, "@"+author)
			}
			if d := shortISODate(firstNonEmpty(it.CreatedAt, it.UpdatedAt)); d != "" {
				details = append(details, d)
			}
			if it.Comments > 0 {
				details = append(details, formatCommentCount(it.Comments))
			}
			if labels := formatInlineLabels(it.Labels); labels != "" {
				details = append(details, "labels: "+labels)
			}
			writeBulletItem(&b, fmt.Sprintf("**#%d** [%s](%s)", it.Number, title, link), details)
		}
		writeListFooter(&b, origURL, meta)
	}

	var pub *time.Time
	if len(items) > 0 {
		pub = textnorm.ParseFlexibleTime(firstNonEmpty(items[0].UpdatedAt, items[0].CreatedAt), time.UTC)
	}
	return finishListOutcome(origURL, fmt.Sprintf("%s/%s Issues", rt.owner, rt.repo), pub, b.String(), sourceIssueList, reqID, noStore)
}

func renderPRListOutcome(origURL string, rt parsedRoute, items []pullWire, meta listPageMeta, reqID string, noStore bool) *core.FetchOutcome {
	var b strings.Builder
	writeListHeader(&b, fmt.Sprintf("%s/%s Pull Requests", rt.owner, rt.repo), rt, meta)
	b.WriteString("\n## Items\n\n")

	if len(items) == 0 {
		b.WriteString("_(No matching pull requests.)_")
	} else {
		for _, pr := range items {
			fallback := fmt.Sprintf("https://github.com/%s/%s/pull/%d", url.PathEscape(rt.owner), url.PathEscape(rt.repo), pr.Number)
			link := safeItemURL(pr.HTMLURL, fallback)
			title := escapeLinkText(pr.Title)
			var details []string
			if code := inlineCode(prDisplayState(pr)); code != "" {
				details = append(details, code)
			}
			if author := textnorm.CleanInline(pr.User.Login); author != "" {
				details = append(details, "@"+author)
			}
			if d := shortISODate(firstNonEmpty(pr.CreatedAt, pr.UpdatedAt)); d != "" {
				details = append(details, d)
			}
			if labels := formatInlineLabels(pr.Labels); labels != "" {
				details = append(details, "labels: "+labels)
			}
			writeBulletItem(&b, fmt.Sprintf("**#%d** [%s](%s)", pr.Number, title, link), details)
		}
		writeListFooter(&b, origURL, meta)
	}

	var pub *time.Time
	if len(items) > 0 {
		pub = textnorm.ParseFlexibleTime(firstNonEmpty(items[0].UpdatedAt, items[0].CreatedAt), time.UTC)
	}
	return finishListOutcome(origURL, fmt.Sprintf("%s/%s Pull Requests", rt.owner, rt.repo), pub, b.String(), sourcePRList, reqID, noStore)
}

func renderDiscussionListOutcome(origURL string, rt parsedRoute, items []discussionWire, meta listPageMeta, reqID string, noStore bool) *core.FetchOutcome {
	var b strings.Builder
	writeListHeader(&b, fmt.Sprintf("%s/%s Discussions", rt.owner, rt.repo), rt, meta)
	b.WriteString("\n## Items\n\n")

	if len(items) == 0 {
		b.WriteString("_(No discussions found.)_")
	} else {
		for _, disc := range items {
			fallback := fmt.Sprintf("https://github.com/%s/%s/discussions/%d", url.PathEscape(rt.owner), url.PathEscape(rt.repo), disc.Number)
			link := safeItemURL(disc.HTMLURL, fallback)
			title := escapeLinkText(disc.Title)
			var details []string
			if code := inlineCode(disc.Category.Name); code != "" {
				details = append(details, code)
			}
			if strings.TrimSpace(disc.AnswerURL) != "" {
				details = append(details, "`answered`")
			}
			if author := textnorm.CleanInline(disc.User.Login); author != "" {
				details = append(details, "@"+author)
			}
			if d := shortISODate(firstNonEmpty(disc.CreatedAt, disc.UpdatedAt)); d != "" {
				details = append(details, d)
			}
			if disc.Comments > 0 {
				details = append(details, formatCommentCount(disc.Comments))
			}
			writeBulletItem(&b, fmt.Sprintf("**#%d** [%s](%s)", disc.Number, title, link), details)
		}
		writeListFooter(&b, origURL, meta)
	}

	var pub *time.Time
	if len(items) > 0 {
		pub = textnorm.ParseFlexibleTime(firstNonEmpty(items[0].UpdatedAt, items[0].CreatedAt), time.UTC)
	}
	return finishListOutcome(origURL, fmt.Sprintf("%s/%s Discussions", rt.owner, rt.repo), pub, b.String(), sourceDiscussionList, reqID, noStore)
}

func renderReleaseListOutcome(origURL string, rt parsedRoute, items []releaseWire, meta listPageMeta, reqID string, noStore bool) *core.FetchOutcome {
	var b strings.Builder
	writeListHeader(&b, fmt.Sprintf("%s/%s Releases", rt.owner, rt.repo), rt, meta)
	b.WriteString("\n## Releases\n\n")

	if len(items) == 0 {
		b.WriteString("_(No releases published.)_")
	} else {
		for _, rel := range items {
			tag := textnorm.CleanInline(rel.TagName)
			name := textnorm.CleanInline(rel.Name)
			if name == "" {
				name = tag
			}
			fallback := fmt.Sprintf("https://github.com/%s/%s/releases/tag/%s", url.PathEscape(rt.owner), url.PathEscape(rt.repo), url.PathEscape(rel.TagName))
			link := safeItemURL(rel.HTMLURL, fallback)
			var details []string
			if tag != "" && !strings.EqualFold(name, tag) {
				if code := inlineCode(tag); code != "" {
					details = append(details, code)
				}
			}
			if rel.Draft {
				details = append(details, "`draft`")
			} else if rel.Prerelease {
				details = append(details, "`prerelease`")
			}
			if author := textnorm.CleanInline(rel.Author.Login); author != "" {
				details = append(details, "@"+author)
			}
			if d := shortISODate(firstNonEmpty(rel.PublishedAt, rel.CreatedAt)); d != "" {
				details = append(details, d)
			}
			writeBulletItem(&b, fmt.Sprintf("**[%s](%s)**", escapeLinkText(name), link), details)
			if summary := extractReleaseSummary(rel.Body, maxReleaseListSummaryRunes); summary != "" {
				fmt.Fprintf(&b, "  %s\n", summary)
			}
		}
		writeListFooter(&b, origURL, meta)
	}

	var pub *time.Time
	if len(items) > 0 {
		pub = textnorm.ParseFlexibleTime(firstNonEmpty(items[0].PublishedAt, items[0].CreatedAt), time.UTC)
	}
	return finishListOutcome(origURL, fmt.Sprintf("%s/%s Releases", rt.owner, rt.repo), pub, b.String(), sourceReleaseList, reqID, noStore)
}

func renderCommitListOutcome(origURL string, rt parsedRoute, items []commitWire, meta listPageMeta, reqID string, noStore bool) *core.FetchOutcome {
	heading := fmt.Sprintf("%s/%s Commits", rt.owner, rt.repo)
	if meta.ref != "" {
		heading = fmt.Sprintf("%s/%s Commits (%s)", rt.owner, rt.repo, textnorm.CleanInline(meta.ref))
	}
	var b strings.Builder
	writeListHeader(&b, heading, rt, meta)
	b.WriteString("\n## Commits\n\n")

	if len(items) == 0 {
		b.WriteString("_(No commits found.)_")
	} else {
		for _, cm := range items {
			shortSHA := textnorm.CleanInline(cm.SHA)
			if len(shortSHA) > 12 {
				shortSHA = shortSHA[:12]
			}
			if shortSHA == "" {
				shortSHA = "commit"
			}
			fallback := fmt.Sprintf("https://github.com/%s/%s/commit/%s", url.PathEscape(rt.owner), url.PathEscape(rt.repo), url.PathEscape(cm.SHA))
			link := safeItemURL(cm.HTMLURL, fallback)
			subject, _, _ := strings.Cut(textnorm.CleanPlainText(cm.Commit.Message), "\n")
			subject = textnorm.CleanInline(subject)
			if subject == "" {
				subject = "(no commit message)"
			}
			author := textnorm.CleanInline(cm.Author.Login)
			if author != "" {
				author = "@" + author
			} else {
				author = textnorm.CleanInline(cm.Commit.Author.Name)
			}
			var details []string
			if author != "" {
				details = append(details, author)
			}
			if d := shortISODate(cm.Commit.Author.Date); d != "" {
				details = append(details, d)
			}
			writeBulletItem(&b, fmt.Sprintf("[`%s`](%s) %s", shortSHA, link, subject), details)
		}
		writeListFooter(&b, origURL, meta)
	}

	var pub *time.Time
	if len(items) > 0 {
		pub = textnorm.ParseFlexibleTime(items[0].Commit.Author.Date, time.UTC)
	}
	return finishListOutcome(origURL, heading, pub, b.String(), sourceCommitList, reqID, noStore)
}

func finishListOutcome(origURL, title string, pub *time.Time, content, sourceType, reqID string, noStore bool) *core.FetchOutcome {
	out := newOutcome(origURL, title, pub, strings.TrimSpace(content), sourceType, reqID, noStore)
	out.Page.Site = "GitHub"
	return out
}

func writeListHeader(b *strings.Builder, heading string, rt parsedRoute, meta listPageMeta) {
	fmt.Fprintf(b, "# %s\n\n", heading)
	fmt.Fprintf(b, "- **Repository**: %s/%s\n", rt.owner, rt.repo)
	if meta.ref != "" {
		fmt.Fprintf(b, "- **Ref**: %s\n", textnorm.CleanInline(meta.ref))
	}
	if meta.searchQuery != "" {
		if code := inlineCode(meta.searchQuery); code != "" {
			fmt.Fprintf(b, "- **Query**: %s\n", code)
		}
	} else if meta.filterLabel != "" {
		fmt.Fprintf(b, "- **Filter**: %s\n", meta.filterLabel)
	}
	if meta.hasTotal {
		fmt.Fprintf(b, "- **Total**: %d\n", meta.totalCount)
	}
	if meta.lastPage > 1 {
		fmt.Fprintf(b, "- **Page**: %d of %d\n", meta.page, meta.lastPage)
	} else if meta.page > 1 || meta.nextPage > 0 {
		fmt.Fprintf(b, "- **Page**: %d\n", meta.page)
	}
}

func writeListFooter(b *strings.Builder, origURL string, meta listPageMeta) {
	if meta.nextPage <= 0 {
		return
	}
	nextURL := buildNextPageURL(origURL, meta.nextPage)
	fmt.Fprintf(b, "\n_(More items available; fetch `%s` to continue.)_\n", nextURL)
}

func writeBulletItem(b *strings.Builder, lead string, details []string) {
	if len(details) > 0 {
		fmt.Fprintf(b, "- %s — %s\n", lead, strings.Join(details, " · "))
		return
	}
	fmt.Fprintf(b, "- %s\n", lead)
}

func inlineCode(raw string) string {
	s := textnorm.CleanInline(raw)
	if s == "" {
		return ""
	}
	return "`" + strings.ReplaceAll(s, "`", "'") + "`"
}

func formatInlineLabels(labels []labelWire) string {
	if len(labels) == 0 {
		return ""
	}
	names := make([]string, 0, len(labels))
	for _, l := range labels {
		if code := inlineCode(l.Name); code != "" {
			names = append(names, code)
		}
	}
	return strings.Join(names, ", ")
}

func formatCommentCount(n int) string {
	if n == 1 {
		return "1 comment"
	}
	return fmt.Sprintf("%d comments", n)
}

func escapeLinkText(raw string) string {
	s := textnorm.CleanInline(raw)
	if s == "" {
		return "(untitled)"
	}
	return markdownLinkEscaper.Replace(s)
}

func safeItemURL(apiHTMLURL, fallback string) string {
	trimmed := strings.TrimSpace(apiHTMLURL)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n()<>\"`") {
		return fallback
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fallback
	}
	return trimmed
}

func buildNextPageURL(origURL string, nextPage int) string {
	u, err := url.Parse(origURL)
	if err != nil {
		return strings.ReplaceAll(origURL, "`", "%60")
	}
	q := u.Query()
	q.Set("page", strconv.Itoa(nextPage))
	u.RawQuery = q.Encode()
	u.Fragment = ""
	return strings.ReplaceAll(u.String(), "`", "%60")
}

func shortISODate(raw string) string {
	s := textnorm.CleanInline(raw)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	return s
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func extractReleaseSummary(body string, maxRunes int) string {
	cleaned := textnorm.CleanPlainText(body)
	if cleaned == "" {
		return ""
	}
	var parts []string
	isBullets := false
	for line := range strings.SplitSeq(cleaned, "\n") {
		s := strings.TrimSpace(line)
		if s == "" {
			if len(parts) > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(s, "#") || strings.HasPrefix(s, "<!--") || strings.HasPrefix(s, "![") {
			continue
		}
		if stripped, ok := stripLeadingBullet(s); ok {
			isBullets = true
			s = stripped
		}
		if s == "" {
			continue
		}
		parts = append(parts, s)
		if textnorm.RuneCount(strings.Join(parts, "; ")) >= maxRunes {
			break
		}
	}
	sep := " "
	if isBullets {
		sep = "; "
	}
	summary := textnorm.CleanInline(strings.Join(parts, sep))
	if summary == "" {
		return ""
	}
	if textnorm.RuneCount(summary) > maxRunes {
		return textnorm.TruncateRunes(summary, maxRunes) + "..."
	}
	return summary
}

func stripLeadingBullet(line string) (string, bool) {
	for _, prefix := range []string{"- ", "* ", "+ "} {
		if rest, ok := strings.CutPrefix(line, prefix); ok {
			return strings.TrimSpace(rest), true
		}
	}
	return line, false
}
