package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"veri/internal/core"
	"veri/internal/provider/providertest"
)

func TestGitHubListRouteMatching(t *testing.T) {
	mustURL := func(s string) *url.URL {
		u, err := url.Parse(s)
		if err != nil {
			t.Fatalf("parse %s: %v", s, err)
		}
		return u
	}

	wantKind := []struct {
		raw  string
		kind routeKind
		ref  string
	}{
		{"https://github.com/maybk/veri/issues", routeIssueList, ""},
		{"https://github.com/maybk/veri/issues?state=closed&page=2", routeIssueList, ""},
		{"https://github.com/maybk/veri/pulls", routePRList, ""},
		{"https://github.com/maybk/veri/discussions", routeDiscussionList, ""},
		{"https://github.com/maybk/veri/releases", routeReleaseList, ""},
		{"https://github.com/maybk/veri/commits", routeCommitList, ""},
		{"https://github.com/maybk/veri/commits/main", routeCommitList, "main"},
		{"https://github.com/maybk/veri/commits/v1.0.0", routeCommitList, "v1.0.0"},
		// 单条详情路由必须保持完全向后兼容
		{"https://github.com/maybk/veri/commit/a1b2c3d4", routeCommit, ""},
		{"https://github.com/maybk/veri/commits/a1b2c3d4", routeCommit, ""},
		{"https://github.com/maybk/veri/issues/42", routeIssue, ""},
		{"https://github.com/maybk/veri/pull/7", routePR, ""},
		{"https://github.com/maybk/veri/discussions/12", routeDiscussion, ""},
		{"https://github.com/maybk/veri/releases/latest", routeReleaseLatest, ""},
		{"https://github.com/maybk/veri/releases/tag/v1.0.0", routeRelease, ""},
		// 高歧义与不支持路径必须拒绝，交由通用提取链处理
		{"https://github.com/maybk/veri/tree/main", routeNone, ""},
		{"https://github.com/maybk/veri/commits/feat/nested", routeNone, ""},
		{"https://github.com/maybk/veri/discussions/categories/general", routeNone, ""},
		{"https://github.com/maybk/veri/pulls/7", routeNone, ""},
		{"https://github.com/maybk/veri/issues/not-a-number", routeNone, ""},
		{"https://github.com/maybk/veri/commits/%2e%2e", routeNone, ""},
		{"https://github.com/maybk/veri/wiki/Home", routeNone, ""},
	}

	for _, tc := range wantKind {
		rt := parseGitHubURL(mustURL(tc.raw))
		if rt.kind != tc.kind || rt.ref != tc.ref {
			t.Errorf("parseGitHubURL(%s) = (kind=%d, ref=%q), want (kind=%d, ref=%q)", tc.raw, rt.kind, rt.ref, tc.kind, tc.ref)
		}
	}
}

func TestGitHubListPagesFetchAndRender(t *testing.T) {
	var seenCommitSHA string
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/maybk/veri/issues":
			w.Header().Set("Link", `<https://api.github.com/repositories/1/issues?page=2>; rel="next", <https://api.github.com/repositories/1/issues?page=4>; rel="last"`)
			_, _ = w.Write([]byte(`[
				{"number":101,"title":"Bug [escape] test\nline2","state":"open","html_url":"https://github.com/maybk/veri/issues/101","comments":2,"created_at":"2026-12-03T10:00:00Z","user":{"login":"alice"},"labels":[{"name":"bug"},{"name":"cli"}]},
				{"number":100,"title":"Mixed PR should be filtered","state":"open","html_url":"https://github.com/maybk/veri/pull/100","created_at":"2026-12-02T10:00:00Z","user":{"login":"bob"},"pull_request":{"url":"https://api.github.com/repos/maybk/veri/pulls/100"}}
			]`))
		case "/repos/maybk/veri/pulls":
			_, _ = w.Write([]byte(`[
				{"number":88,"title":"feat: draft pr","state":"open","draft":true,"html_url":"https://github.com/maybk/veri/pull/88","created_at":"2026-12-03T08:00:00Z","user":{"login":"carol"}},
				{"number":87,"title":"fix: merged pr","state":"closed","merged_at":"2026-12-02T09:00:00Z","html_url":"https://github.com/maybk/veri/pull/87","created_at":"2026-12-01T08:00:00Z","user":{"login":"dave"}}
			]`))
		case "/repos/maybk/veri/discussions":
			_, _ = w.Write([]byte(`[
				{"number":15,"title":"How to configure proxy?","state":"open","html_url":"https://github.com/maybk/veri/discussions/15","comments":4,"created_at":"2026-12-03T07:00:00Z","answer_html_url":"https://github.com/maybk/veri/discussions/15#a","category":{"name":"Q&A"},"user":{"login":"erin"}}
			]`))
		case "/repos/maybk/veri/releases":
			longBody := "## Changelog\n\n- First bullet item\n- " + strings.Repeat("release note detail ", 25)
			_, _ = w.Write([]byte(`[
				{"name":null,"tag_name":"v1.10.0-rc1","prerelease":true,"html_url":"https://github.com/maybk/veri/releases/tag/v1.10.0-rc1","published_at":"2026-12-02T05:00:00Z","author":{"login":"maybk"},"body":"` + strings.ReplaceAll(longBody, "\n", `\n`) + `"}
			]`))
		case "/repos/maybk/veri/commits":
			seenCommitSHA = r.URL.Query().Get("sha")
			_, _ = w.Write([]byte(`[
				{"sha":"48b26c69ffee94fe2208","html_url":"https://github.com/maybk/veri/commit/48b26c69ffee94fe2208","commit":{"message":"fix(sync): handle [edge] case\n\nmore details","author":{"name":"May","date":"2026-12-03T06:00:00Z"}},"author":{"login":"maybk"}}
			]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer apiSrv.Close()

	p, _, err := New(Options{APIBaseURL: apiSrv.URL, RawBaseURL: apiSrv.URL}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Issues 列表：过滤 PR、转义链接文本中的括号、生成 github.com 翻页链接而不泄露 api.github.com
	issuesOut, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/issues"})
	if err != nil || issuesOut.Page.SourceType != sourceIssueList || issuesOut.Page.Site != "GitHub" {
		t.Fatalf("unexpected issues list: %+v err=%v", issuesOut, err)
	}
	content := issuesOut.Page.Content
	if !strings.Contains(content, `Bug \[escape\] test line2`) || strings.Contains(content, "Mixed PR should be filtered") {
		t.Fatalf("unexpected issues rendering/filtering:\n%s", content)
	}
	if !strings.Contains(content, "Page**: 1 of 4") || !strings.Contains(content, "https://github.com/maybk/veri/issues?page=2") || strings.Contains(content, "api.github.com") {
		t.Fatalf("unexpected pagination rendering:\n%s", content)
	}

	// 2. PR 列表：区分 draft 与 merged
	prsOut, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/pulls"})
	if err != nil || prsOut.Page.SourceType != sourcePRList {
		t.Fatalf("unexpected PR list: %+v err=%v", prsOut, err)
	}
	if !strings.Contains(prsOut.Page.Content, "`draft`") || !strings.Contains(prsOut.Page.Content, "`merged`") {
		t.Fatalf("expected draft and merged PR states:\n%s", prsOut.Page.Content)
	}

	// 3. Discussions 列表：分类、answered、评论数
	discOut, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/discussions"})
	if err != nil || discOut.Page.SourceType != sourceDiscussionList {
		t.Fatalf("unexpected discussions list: %+v err=%v", discOut, err)
	}
	if !strings.Contains(discOut.Page.Content, "`Q&A`") || !strings.Contains(discOut.Page.Content, "`answered`") || !strings.Contains(discOut.Page.Content, "4 comments") {
		t.Fatalf("unexpected discussions content:\n%s", discOut.Page.Content)
	}

	// 4. Releases 列表：null name 回退 tag_name、prerelease、剥离前导列表符号与首段摘要截断
	relOut, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/releases"})
	if err != nil || relOut.Page.SourceType != sourceReleaseList {
		t.Fatalf("unexpected releases list: %+v err=%v", relOut, err)
	}
	if !strings.Contains(relOut.Page.Content, "**[v1.10.0-rc1](https://github.com/maybk/veri/releases/tag/v1.10.0-rc1)**") ||
		!strings.Contains(relOut.Page.Content, "`prerelease`") ||
		!strings.Contains(relOut.Page.Content, "\n  First bullet item; ") ||
		!strings.Contains(relOut.Page.Content, "...") {
		t.Fatalf("unexpected releases content:\n%s", relOut.Page.Content)
	}

	// 5. Commits 列表：默认分支与单段 ref
	cmDefault, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/commits"})
	if err != nil || cmDefault.Page.SourceType != sourceCommitList || seenCommitSHA != "" {
		t.Fatalf("unexpected default commits list: %+v sha=%q err=%v", cmDefault, seenCommitSHA, err)
	}
	cmMain, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/commits/main"})
	if err != nil || cmMain.Page.SourceType != sourceCommitList || seenCommitSHA != "main" {
		t.Fatalf("unexpected ref commits list: %+v sha=%q err=%v", cmMain, seenCommitSHA, err)
	}
	if !strings.Contains(cmMain.Page.Content, "[`48b26c69ffee`](https://github.com/maybk/veri/commit/48b26c69ffee94fe2208) fix(sync): handle [edge] case") {
		t.Fatalf("unexpected commit list rendering:\n%s", cmMain.Page.Content)
	}
}

func TestGitHubListQuerySimplificationAndSearchScope(t *testing.T) {
	var hitPaths []string
	var lastQuery url.Values

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitPaths = append(hitPaths, r.URL.Path)
		lastQuery = r.URL.Query()
		switch r.URL.Path {
		case "/repos/maybk/veri/issues":
			_, _ = w.Write([]byte(`[]`))
		case "/repos/maybk/veri/pulls":
			_, _ = w.Write([]byte(`[]`))
		case "/search/issues":
			_, _ = w.Write([]byte(`{
				"total_count": 12,
				"items": [
					{"number":55,"title":"Memory leak fix","state":"closed","html_url":"https://github.com/maybk/veri/pull/55","created_at":"2026-12-01T00:00:00Z","user":{"login":"alice"},"pull_request":{"merged_at":"2026-12-02T00:00:00Z"}}
				]
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer apiSrv.Close()

	p, _, err := New(Options{APIBaseURL: apiSrv.URL, RawBaseURL: apiSrv.URL}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}

	// 1. 网页版简单 ?q= 自动降级走 core /repos/.../issues（保护 10/min Search 配额）
	_, err = p.Fetch(context.Background(), &core.FetchRequest{
		URL: `https://github.com/maybk/veri/issues?q=is%3Aissue+state%3Aclosed+label%3A%22good+first+issue%22+sort%3Aupdated-asc&page=999`,
	})
	if err != nil {
		t.Fatalf("simplified issue query failed: %v", err)
	}
	if hitPaths[len(hitPaths)-1] != "/repos/maybk/veri/issues" ||
		lastQuery.Get("state") != "closed" ||
		lastQuery.Get("labels") != "good first issue" ||
		lastQuery.Get("sort") != "updated" ||
		lastQuery.Get("direction") != "asc" ||
		lastQuery.Get("page") != "100" {
		t.Fatalf("expected simplified core API call with clamped page=100, path=%v query=%v", hitPaths, lastQuery)
	}

	// 2. 网页版简单 PR ?q=（含 pull-request 别名）自动降级走 core /repos/.../pulls
	_, err = p.Fetch(context.Background(), &core.FetchRequest{
		URL: "https://github.com/maybk/veri/pulls?q=is%3Apull-request+is%3Aopen&page=-3",
	})
	if err != nil {
		t.Fatalf("simplified PR query failed: %v", err)
	}
	if hitPaths[len(hitPaths)-1] != "/repos/maybk/veri/pulls" || lastQuery.Get("state") != "open" || lastQuery.Get("page") != "1" {
		t.Fatalf("expected simplified core PR API call with page=1, path=%v query=%v", hitPaths, lastQuery)
	}

	// 3. 复杂 ?q= 走 /search/issues，且必须剥离外部 repo/org/user/owner 跨仓限定并强制锁定当前仓
	searchOut, err := p.Fetch(context.Background(), &core.FetchRequest{
		URL: "https://github.com/maybk/veri/pulls?q=repo%3Aevil%2Fother+org%3Abad+user%3Ahacker+owner%3Aother+is%3Aissue+is%3Amerged+memory+leak",
	})
	if err != nil {
		t.Fatalf("search PR query failed: %v", err)
	}
	if hitPaths[len(hitPaths)-1] != "/search/issues" {
		t.Fatalf("expected /search/issues call, got %v", hitPaths)
	}
	if gotQ := lastQuery.Get("q"); gotQ != "repo:maybk/veri is:pr is:merged memory leak" {
		t.Fatalf("unexpected sanitized search q: %q", gotQ)
	}
	if !strings.Contains(searchOut.Page.Content, "**Total**: 12") || !strings.Contains(searchOut.Page.Content, "`merged`") {
		t.Fatalf("unexpected search PR rendering:\n%s", searchOut.Page.Content)
	}

	// 4. 仅含恶意跨仓限定的 ?q= 剥离后应回退当前仓 core API，不消耗 Search 配额
	_, err = p.Fetch(context.Background(), &core.FetchRequest{
		URL: "https://github.com/maybk/veri/issues?q=repo%3Aevil%2Fother",
	})
	if err != nil || hitPaths[len(hitPaths)-1] != "/repos/maybk/veri/issues" {
		t.Fatalf("expected stripped cross-repo query to fall back to core API, paths=%v err=%v", hitPaths, err)
	}

	// 5. 超过 256 字符的搜索查询直接返回 CodeInvalidArgument
	tooLong := strings.Repeat("a", 260)
	_, err = p.Fetch(context.Background(), &core.FetchRequest{
		URL: "https://github.com/maybk/veri/issues?q=" + tooLong,
	})
	if core.AsError(err).Code != core.CodeInvalidArgument {
		t.Fatalf("expected CodeInvalidArgument for >256 search query, got %v", err)
	}
}

func TestGitHubListEmptyAndErrorSemantics(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/maybk/empty/issues":
			_, _ = w.Write([]byte(`[]`))
		case "/repos/maybk/pronly/issues":
			w.Header().Set("Link", `<https://api.github.com/repositories/2/issues?page=2>; rel="next"`)
			_, _ = w.Write([]byte(`[{"number":9,"title":"Only PR","state":"open","pull_request":{"url":"https://api.github.com/x"}}]`))
		case "/repos/maybk/veri/discussions":
			w.WriteHeader(http.StatusGone)
			_, _ = w.Write([]byte(`{"message":"Discussions are disabled for this repo","status":"410"}`))
		case "/search/issues":
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"message":"Validation Failed","errors":[{"message":"The listed users and repositories cannot be searched."}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer apiSrv.Close()

	p, _, err := New(Options{APIBaseURL: apiSrv.URL, RawBaseURL: apiSrv.URL}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}

	emptyOut, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/empty/issues"})
	if err != nil || !strings.Contains(emptyOut.Page.Content, "No matching issues") {
		t.Fatalf("expected clean empty list outcome, got out=%+v err=%v", emptyOut, err)
	}

	prOnlyOut, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/pronly/issues"})
	if err != nil || !strings.Contains(prOnlyOut.Page.Content, "all returned entries were pull requests") ||
		!strings.Contains(prOnlyOut.Page.Content, "https://github.com/maybk/pronly/issues?page=2") {
		t.Fatalf("expected PR-only page pagination hint, got out=%+v err=%v", prOnlyOut, err)
	}

	_, err = p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/discussions"})
	seGone := core.AsError(err)
	if seGone.Code != core.CodeContentUnavailable || seGone.Status != http.StatusGone || !strings.Contains(seGone.Message, "Discussions are disabled") {
		t.Fatalf("expected 410 mapped to CodeContentUnavailable with detail, got %+v", seGone)
	}

	_, err = p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/issues?q=timeout"})
	se422 := core.AsError(err)
	if se422.Code != core.CodeInvalidArgument || !strings.Contains(se422.Message, "cannot be searched") {
		t.Fatalf("expected 422 mapped to CodeInvalidArgument with nested error message, got %+v", se422)
	}
}

func TestGitHubListTokenAuthRateLimitAndNoStore(t *testing.T) {
	var seenAuth []string
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		seenAuth = append(seenAuth, auth)

		switch r.URL.Path {
		case "/repos/org/private/issues":
			switch auth {
			case "Bearer ghp_secondary_limited":
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message":"You have exceeded a secondary rate limit."}`))
			case "Bearer ghp_healthy":
				w.Header().Set("Cache-Control", "private, no-store")
				_, _ = w.Write([]byte(`[{"number":1,"title":"Private issue","state":"open","html_url":"https://github.com/org/private/issues/1","created_at":"2026-12-03T00:00:00Z","user":{"login":"alice"}}]`))
			case "Bearer ghp_no_scope":
				w.Header().Set("X-RateLimit-Remaining", "4999")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message":"Resource not accessible by personal access token"}`))
			default:
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
			}
		case "/search/issues":
			w.Header().Set("X-RateLimit-Resource", "search")
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
		}
	}))
	defer apiSrv.Close()

	// 1. 多 Token 池：主 Token 触发二级限流（403 + Retry-After）时自动切备用 Token 并保留私有库 no-store 标记
	pPool, _, err := New(Options{
		Tokens:     []string{"ghp_secondary_limited", "ghp_healthy"},
		APIBaseURL: apiSrv.URL,
		RawBaseURL: apiSrv.URL,
	}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}
	out, err := pPool.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/org/private/issues"})
	if err != nil || !out.NoStore || !strings.Contains(out.Page.Content, "Private issue") {
		t.Fatalf("expected failover to ghp_healthy with NoStore=true, got out=%+v err=%v", out, err)
	}
	if len(seenAuth) != 2 || seenAuth[0] != "Bearer ghp_secondary_limited" || seenAuth[1] != "Bearer ghp_healthy" {
		t.Fatalf("unexpected token failover sequence: %v", seenAuth)
	}

	// 2. 已配置 Token 遇到非限流 403（缺少私有库权限）必须映射为 CodeBlockedByPolicy，不误判限流
	pNoScope, _, err := New(Options{
		Tokens:     []string{"ghp_no_scope"},
		APIBaseURL: apiSrv.URL,
		RawBaseURL: apiSrv.URL,
	}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pNoScope.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/org/private/issues"}); core.AsError(err).Code != core.CodeBlockedByPolicy {
		t.Fatalf("expected 403 permission error to map to CodeBlockedByPolicy, got %+v", core.AsError(err))
	}

	// 3. 已配置 Token 触发 Search 限流时，提示等待冷却/扩池（不误提示未配置 GITHUB_TOKEN）
	pAuthRL, _, err := New(Options{
		Tokens:     []string{"ghp_exhausted"},
		APIBaseURL: apiSrv.URL,
		RawBaseURL: apiSrv.URL,
	}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}
	_, err = pAuthRL.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/org/private/issues?q=panic"})
	seAuthRL := core.AsError(err)
	if seAuthRL.Code != core.CodeRateLimited || !strings.Contains(seAuthRL.Message, "Search API") || strings.Contains(seAuthRL.Hint, "from 60 to 5,000") {
		t.Fatalf("expected authenticated search rate-limit hint, got %+v", seAuthRL)
	}

	// 4. 匿名模式触发 Search 限流时，精准提示 10 -> 30 requests/minute 及 GITHUB_TOKEN
	pAnon, _, err := New(Options{APIBaseURL: apiSrv.URL, RawBaseURL: apiSrv.URL}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}
	_, err = pAnon.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/org/private/issues?q=panic"})
	seAnonRL := core.AsError(err)
	if seAnonRL.Code != core.CodeRateLimited || !strings.Contains(seAnonRL.Hint, "GITHUB_TOKEN") || !strings.Contains(seAnonRL.Hint, "10 to 30") {
		t.Fatalf("expected anonymous search rate-limit hint, got %+v", seAnonRL)
	}
}

func TestGitHubListMalformedJSONAndUpstreamErrors(t *testing.T) {
	mode := "malformed"
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		switch mode {
		case "malformed":
			_, _ = w.Write([]byte(`{not valid json`))
		case "server_error":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"message":"service unavailable"}`))
		}
	}))
	defer apiSrv.Close()

	p, _, err := New(Options{APIBaseURL: apiSrv.URL, RawBaseURL: apiSrv.URL}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}

	urls := []string{
		"https://github.com/maybk/veri/issues",
		"https://github.com/maybk/veri/issues?q=panic",
		"https://github.com/maybk/veri/pulls",
		"https://github.com/maybk/veri/discussions",
		"https://github.com/maybk/veri/releases",
		"https://github.com/maybk/veri/commits/main",
	}

	for _, u := range urls {
		_, err := p.Fetch(context.Background(), &core.FetchRequest{URL: u})
		if core.AsError(err).Code != core.CodeUpstreamBadResponse {
			t.Errorf("malformed JSON on %s: got code=%q err=%v, want %q", u, core.AsError(err).Code, err, core.CodeUpstreamBadResponse)
		}
	}

	mode = "server_error"
	for _, u := range urls {
		_, err := p.Fetch(context.Background(), &core.FetchRequest{URL: u})
		if core.AsError(err).Code != core.CodeUpstreamUnavailable {
			t.Errorf("HTTP 503 on %s: got code=%q err=%v, want %q", u, core.AsError(err).Code, err, core.CodeUpstreamUnavailable)
		}
	}
}

func TestGitHubListQueryAdversarialBoundaries(t *testing.T) {
	// 1. 非法百分号编码与非法参数白名单外值应安全回退默认值，不崩溃
	lqBad, err := parseIssueListQuery("state=bogus&sort=hacked&direction=sideways&page=abc&bad=%ZZ", "maybk", "veri", false)
	if err != nil {
		t.Fatalf("unexpected error on malformed query: %v", err)
	}
	if lqBad.useSearch || lqBad.state != "open" || lqBad.sort != "" || lqBad.direction != "" || lqBad.page != 1 {
		t.Fatalf("expected safe defaults for invalid params, got %+v", lqBad)
	}

	// 2. 控制字符、NUL 与换行注入应被剥离
	lqCtrl, err := parseIssueListQuery("q=panic%00%0A%0Dtimeout", "maybk", "veri", false)
	if err != nil || !lqCtrl.useSearch {
		t.Fatalf("expected search query with cleaned control chars, got %+v err=%v", lqCtrl, err)
	}
	if strings.ContainsAny(lqCtrl.searchQ, "\x00\r\n") {
		t.Fatalf("control characters leaked into searchQ: %q", lqCtrl.searchQ)
	}

	// 3. 未闭合引号、含逗号标签、矛盾状态严禁错误降级走 core REST API
	for _, rawQ := range []string{
		`q=is:issue+label:"unclosed`,
		`q=is:issue+label:"a,b"`,
		`q=is:issue+is:open+is:closed`,
		`q=is:issue+author:alice`,
	} {
		lq, err := parseIssueListQuery(rawQ, "maybk", "veri", false)
		if err != nil || !lq.useSearch {
			t.Errorf("expected %q to stay on Search API instead of lossy core downgrade, got %+v err=%v", rawQ, lq, err)
		}
	}

	// 4. Link 响应头畸形与变体解析
	linkCases := []struct {
		header   string
		wantNext int
		wantLast int
	}{
		{"", 0, 0},
		{"garbage without brackets", 0, 0},
		{"<https://api.github.com/x?page=abc>; rel=\"next\", <https://api.github.com/x?page=-2>; rel=\"last\"", 0, 0},
		{"<https://api.github.com/x?page=3>; rel=next, <https://api.github.com/x?page=9>; title=\"end\"; REL=LAST", 3, 9},
		{"<https://api.github.com/x?page=1>; rel=\"prev\"", 0, 0},
	}
	for _, tc := range linkCases {
		next, last := parseLinkPagination(tc.header)
		if next != tc.wantNext || last != tc.wantLast {
			t.Errorf("parseLinkPagination(%q) = (%d, %d), want (%d, %d)", tc.header, next, last, tc.wantNext, tc.wantLast)
		}
	}
}

func TestGitHubListAdversarialMarkdownAndEmptyFields(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/maybk/veri/issues":
			_, _ = w.Write([]byte(`[
				{"number":5,"title":"trailing backslash \\","state":"open","html_url":"javascript:alert(1)","user":{"login":""}},
				{"number":6,"title":"","state":"open","html_url":"https://github.com/maybk/veri/issues/6)bad","user":{"login":"alice"}}
			]`))
		case "/repos/maybk/veri/releases":
			_, _ = w.Write([]byte(`[
				{"name":"","tag_name":"","html_url":"https://github.com/maybk/veri/releases/tag/v0","body":"# Title Only\n\n<!-- hidden -->\n![badge](https://img.example/a.svg)\n"}
			]`))
		case "/repos/maybk/veri/commits":
			_, _ = w.Write([]byte(`[
				{"sha":"","html_url":"ftp://evil.example/x","commit":{"message":"","author":{"name":"","date":""}}}
			]`))
		case "/repos/maybk/veri/pulls", "/repos/maybk/veri/discussions":
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer apiSrv.Close()

	p, _, err := New(Options{APIBaseURL: apiSrv.URL, RawBaseURL: apiSrv.URL}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}

	issuesOut, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/issues"})
	if err != nil {
		t.Fatalf("issues adversarial fetch failed: %v", err)
	}
	if !strings.Contains(issuesOut.Page.Content, `[trailing backslash \\](https://github.com/maybk/veri/issues/5)`) {
		t.Fatalf("expected escaped trailing backslash and safe fallback URL:\n%s", issuesOut.Page.Content)
	}
	if strings.Contains(issuesOut.Page.Content, "javascript:") || !strings.Contains(issuesOut.Page.Content, `[(untitled)](https://github.com/maybk/veri/issues/6)`) {
		t.Fatalf("expected untitled fallback and sanitized URL:\n%s", issuesOut.Page.Content)
	}

	relOut, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/releases"})
	if err != nil {
		t.Fatalf("releases adversarial fetch failed: %v", err)
	}
	if !strings.Contains(relOut.Page.Content, "**[(untitled)](https://github.com/maybk/veri/releases/tag/v0)**") ||
		strings.Contains(relOut.Page.Content, "hidden") || strings.Contains(relOut.Page.Content, "img.example") {
		t.Fatalf("unexpected adversarial release rendering:\n%s", relOut.Page.Content)
	}

	cmOut, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/commits"})
	if err != nil {
		t.Fatalf("commits adversarial fetch failed: %v", err)
	}
	if strings.Contains(cmOut.Page.Content, "ftp://") || !strings.Contains(cmOut.Page.Content, "[`commit`](https://github.com/maybk/veri/commit/) (no commit message)") {
		t.Fatalf("unexpected adversarial commit rendering:\n%s", cmOut.Page.Content)
	}

	prEmpty, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/pulls"})
	if err != nil || !strings.Contains(prEmpty.Page.Content, "No matching pull requests") {
		t.Fatalf("unexpected empty PR list: %+v err=%v", prEmpty, err)
	}
	discEmpty, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/veri/discussions"})
	if err != nil || !strings.Contains(discEmpty.Page.Content, "No discussions found") {
		t.Fatalf("unexpected empty discussions list: %+v err=%v", discEmpty, err)
	}
}

func TestGitHubListStaleToken401FallbackAndPrivatePreserve(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth == "Bearer ghp_expired" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Bad credentials"}`))
			return
		}
		if r.URL.Path == "/repos/maybk/public/issues" {
			_, _ = w.Write([]byte(`[{"number":1,"title":"Public issue","state":"open","html_url":"https://github.com/maybk/public/issues/1"}]`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
	}))
	defer apiSrv.Close()

	p, _, err := New(Options{
		Tokens:     []string{"ghp_expired"},
		APIBaseURL: apiSrv.URL,
		RawBaseURL: apiSrv.URL,
	}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}

	pubOut, err := p.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/public/issues"})
	if err != nil || !strings.Contains(pubOut.Page.Content, "Public issue") {
		t.Fatalf("expected stale token 401 on public list to fall back anonymously, got out=%+v err=%v", pubOut, err)
	}

	pPriv, _, err := New(Options{
		Tokens:     []string{"ghp_expired"},
		APIBaseURL: apiSrv.URL,
		RawBaseURL: apiSrv.URL,
	}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pPriv.Fetch(context.Background(), &core.FetchRequest{URL: "https://github.com/maybk/private/issues"}); core.AsError(err).Code != core.CodeAuthFailed {
		t.Fatalf("expected private list with expired token to preserve CodeAuthFailed, got %+v", core.AsError(err))
	}
}

func TestGitHubListDoesNotRegressSingleItemRoutes(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/maybk/veri/issues":
			_, _ = w.Write([]byte(`[{"number":2,"title":"List issue","state":"open"}]`))
		case "/repos/maybk/veri/issues/42":
			_, _ = w.Write([]byte(`{"title":"Single issue","state":"open","body":"detail","user":{"login":"a"}}`))
		case "/repos/maybk/veri/issues/42/comments", "/repos/maybk/veri/issues/7/comments", "/repos/maybk/veri/pulls/7/comments":
			_, _ = w.Write([]byte(`[]`))
		case "/repos/maybk/veri/pulls":
			_, _ = w.Write([]byte(`[{"number":9,"title":"List PR","state":"open"}]`))
		case "/repos/maybk/veri/pulls/7":
			_, _ = w.Write([]byte(`{"title":"Single PR","state":"open","draft":true,"body":"pr detail","user":{"login":"b"}}`))
		case "/repos/maybk/veri/commits":
			_, _ = w.Write([]byte(`[{"sha":"111122223333","commit":{"message":"list commit","author":{"name":"m"}}}]`))
		case "/repos/maybk/veri/commits/a1b2c3d4":
			_, _ = w.Write([]byte(`{"sha":"a1b2c3d40000","commit":{"message":"single commit","author":{"name":"m"}},"files":[{"filename":"a.go","status":"modified","patch":"@@ -1 +1 @@"}]}`))
		case "/repos/maybk/veri/releases":
			_, _ = w.Write([]byte(`[{"tag_name":"v1.0.0","name":"v1.0.0"}]`))
		case "/repos/maybk/veri/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v1.0.0","name":"v1.0.0 Latest","body":"full release body"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer apiSrv.Close()

	p, _, err := New(Options{APIBaseURL: apiSrv.URL, RawBaseURL: apiSrv.URL}, providertest.NewTestAPIClient(t))
	if err != nil {
		t.Fatal(err)
	}

	checks := []struct {
		url      string
		wantType string
		wantText string
	}{
		{"https://github.com/maybk/veri/issues", sourceIssueList, "List issue"},
		{"https://github.com/maybk/veri/issues/42", core.SourceGitHubIssue, "Single issue"},
		{"https://github.com/maybk/veri/pulls", sourcePRList, "List PR"},
		{"https://github.com/maybk/veri/pull/7", core.SourceGitHubPR, "**State**: draft"},
		{"https://github.com/maybk/veri/commits", sourceCommitList, "list commit"},
		{"https://github.com/maybk/veri/commits/main", sourceCommitList, "list commit"},
		{"https://github.com/maybk/veri/commits/a1b2c3d4", core.SourceGitHubCommit, "```diff"},
		{"https://github.com/maybk/veri/commit/a1b2c3d4", core.SourceGitHubCommit, "```diff"},
		{"https://github.com/maybk/veri/releases", sourceReleaseList, "v1.0.0"},
		{"https://github.com/maybk/veri/releases/latest", core.SourceGitHubRelease, "full release body"},
	}

	for _, tc := range checks {
		out, err := p.Fetch(context.Background(), &core.FetchRequest{URL: tc.url})
		if err != nil || out.Page.SourceType != tc.wantType || !strings.Contains(out.Page.Content, tc.wantText) {
			t.Errorf("Fetch(%s) = (type=%q, err=%v), want type=%q containing %q", tc.url, outPageType(out), err, tc.wantType, tc.wantText)
		}
	}
}

func outPageType(out *core.FetchOutcome) string {
	if out == nil || out.Page == nil {
		return ""
	}
	return out.Page.SourceType
}
