package llmwire

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"veri/internal/core"
)

func TestExtractErrorDetailAndClassifyStandardHTTPError(t *testing.T) {
	msg, code := ExtractErrorDetail([]byte(`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`))
	if msg != "Overloaded" || code != "overloaded_error" {
		t.Fatalf("unexpected Anthropic detail: msg=%q code=%q", msg, code)
	}

	msg, code = ExtractErrorDetail([]byte(`{"message":"flat error","code":"bad_param"}`))
	if msg != "flat error" || code != "bad_param" {
		t.Fatalf("unexpected flat detail: msg=%q code=%q", msg, code)
	}

	msg, code = ExtractErrorDetail([]byte("  plain upstream error  "))
	if msg != "plain upstream error" || code != "" {
		t.Fatalf("unexpected plain detail: msg=%q code=%q", msg, code)
	}

	hints := ErrorHints{AuthHint: "check key", PaymentHint: "top up", ModelHint: "set model"}
	cases := []struct {
		name      string
		status    int
		body      string
		wantCode  core.Code
		wantRetry bool
		wantHint  string
	}{
		{name: "safety", status: 400, body: `{"error":{"code":"content_filter","message":"violates safety policy"}}`, wantCode: core.CodeBlockedByPolicy, wantRetry: false},
		{name: "billing_400", status: 400, body: `{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API."}}`, wantCode: core.CodeInsufficientBalance, wantHint: "top up"},
		{name: "model_400", status: 400, body: `{"error":{"type":"invalid_request_error","message":"model not found"}}`, wantCode: core.CodeInvalidArgument, wantHint: "set model"},
		{name: "not_found_404", status: 404, body: `{"error":{"message":"not found"}}`, wantCode: core.CodeInvalidArgument, wantHint: "set model"},
		{name: "auth_401", status: 401, body: `{"error":{"message":"invalid key"}}`, wantCode: core.CodeAuthFailed, wantHint: "check key"},
		{name: "payment_402", status: 402, body: `{"error":{"message":"insufficient balance"}}`, wantCode: core.CodeInsufficientBalance, wantHint: "top up"},
		{name: "forbidden_billing", status: 403, body: `{"error":{"message":"spend limit reached"}}`, wantCode: core.CodeInsufficientBalance, wantHint: "top up"},
		{name: "forbidden_auth", status: 403, body: `{"error":{"message":"permission denied"}}`, wantCode: core.CodeAuthFailed, wantHint: "check key"},
		{name: "rate_429", status: 429, body: `{"error":{"message":"too many requests"}}`, wantCode: core.CodeRateLimited, wantRetry: true},
		{name: "quota_429", status: 429, body: `{"error":{"message":"quota exceeded"}}`, wantCode: core.CodeInsufficientBalance, wantHint: "top up"},
		{name: "timeout_504", status: 504, body: ``, wantCode: core.CodeUpstreamTimeout, wantRetry: true},
		{name: "overloaded_529", status: 529, body: `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`, wantCode: core.CodeUpstreamUnavailable, wantRetry: true},
		{name: "server_502", status: 502, body: `bad gateway`, wantCode: core.CodeUpstreamUnavailable, wantRetry: true},
		{name: "weird_418", status: http.StatusTeapot, body: `teapot`, wantCode: core.CodeUpstreamBadResponse, wantRetry: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			se := ClassifyStandardHTTPError("demo", tc.status, []byte(tc.body), hints)
			if se.Code != tc.wantCode || se.Retryable != tc.wantRetry {
				t.Fatalf("got code=%s retry=%v, want code=%s retry=%v (err=%+v)", se.Code, se.Retryable, tc.wantCode, tc.wantRetry, se)
			}
			if tc.wantHint != "" && se.Hint != tc.wantHint {
				t.Fatalf("got hint=%q, want %q", se.Hint, tc.wantHint)
			}
		})
	}
}

func TestClassifyStandardStreamError(t *testing.T) {
	cases := []struct {
		code     string
		msg      string
		wantCode core.Code
	}{
		{"content_filter", "blocked", core.CodeBlockedByPolicy},
		{"authentication_error", "bad key", core.CodeAuthFailed},
		{"billing_error", "insufficient credits", core.CodeInsufficientBalance},
		{"rate_limit_error", "slow down", core.CodeRateLimited},
		{"overloaded_error", "overloaded", core.CodeUpstreamUnavailable},
		{"invalid_request_error", "bad param", core.CodeInvalidArgument},
		{"timeout_error", "timed out", core.CodeUpstreamTimeout},
		{"", "", core.CodeUpstreamUnavailable},
	}
	for _, tc := range cases {
		se := ClassifyStandardStreamError("demo", tc.code, tc.msg)
		if se.Code != tc.wantCode {
			t.Fatalf("(%q,%q) -> %s, want %s", tc.code, tc.msg, se.Code, tc.wantCode)
		}
	}

	// JSON 错误消息与流错误消息必须剥离换行控制符并限制长度。
	huge := "bad\r\n" + strings.Repeat("x", 600)
	cleanMsg, _ := ExtractErrorDetail([]byte(`{"error":{"message":"` + strings.ReplaceAll(huge, "\r\n", `\r\n`) + `"}}`))
	if strings.ContainsAny(cleanMsg, "\r\n") || len([]rune(cleanMsg)) > maxFallbackErrorRunes {
		t.Fatalf("ExtractErrorDetail did not sanitize/cap message: len=%d msg=%q", len([]rune(cleanMsg)), cleanMsg)
	}
	seLong := ClassifyStandardStreamError("demo", "rate_limit_error", huge)
	if strings.ContainsAny(seLong.Message, "\r\n") || len([]rune(seLong.Message)) > maxFallbackErrorRunes {
		t.Fatalf("ClassifyStandardStreamError did not sanitize/cap message: %q", seLong.Message)
	}

	// 非 SSE 200 响应体检查：无 error 对象返回 nil，内嵌 error 按流错误分类。
	inspect := NonSSEBodyInspector("demo")
	if got := inspect(http.StatusOK, nil, []byte(`{"id":"ok","choices":[]}`)); got != nil {
		t.Fatalf("expected nil for non-error JSON body, got %+v", got)
	}
	if got := inspect(http.StatusOK, nil, []byte(`{"error":{"type":"rate_limit_error","message":"slow down"}}`)); got == nil || got.Code != core.CodeRateLimited || got.Status != http.StatusOK {
		t.Fatalf("expected rate_limited from embedded 200 error, got %+v", got)
	}
}

func TestCitationIndexRejectsUnsafeURLAndCleansNoiseTitles(t *testing.T) {
	idx := NewCitationIndex("demo")
	if n, ok := idx.Assign("javascript:alert(1)", "bad", "", "", "web", nil); ok || n != 0 {
		t.Fatalf("unsafe URL must not receive an index: n=%d ok=%v", n, ok)
	}
	pub := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	n1, ok1 := idx.Assign("https://www.go.dev/doc?utm_source=x", "1", "", "", "web", nil)
	n1Dup, okDup := idx.Assign("https://go.dev/doc", "Go Docs", "Go Official", "Official docs", "web", &pub)
	if !ok1 || !okDup || n1 != 1 || n1Dup != 1 {
		t.Fatalf("expected reused index 1, got (%d,%v) and (%d,%v)", n1, ok1, n1Dup, okDup)
	}
	// 短纯数字角标（1..999）与裸 URL 标题应清空，但合法年份/作品名（如 "1984"）必须保留。
	n2, ok2 := idx.Assign("https://x.com/golang/status/123", "https://x.com/golang/status/123", "", "", "x", nil)
	n3, ok3 := idx.Assign("https://books.example/1984", "1984", "", "", "web", nil)
	if !ok2 || n2 != 2 || !ok3 || n3 != 3 {
		t.Fatalf("expected index 2 and 3, got (%d,%v) (%d,%v)", n2, ok2, n3, ok3)
	}
	idx.AddConsulted("https://go.dev/doc", "Ignored", "", "", "web", nil)
	idx.AddConsulted("https://pkg.go.dev/net/http", "https://pkg.go.dev/net/http", "", "", "web", nil)
	idx.AddConsulted("ftp://invalid.example/file", "", "", "", "web", nil)

	cits, warns := idx.Finalize()
	if len(cits) != 4 || !cits[0].Cited || cits[0].Index != 1 || cits[0].Title != "Go Docs" || cits[0].Site != "Go Official" || cits[0].Published == nil {
		t.Fatalf("unexpected finalized citations: %+v", cits)
	}
	if !cits[1].Cited || cits[1].Title != "" || cits[1].Source != "x" {
		t.Fatalf("expected bare-URL title cleared on cited entry: %+v", cits[1])
	}
	if !cits[2].Cited || cits[2].Title != "1984" {
		t.Fatalf("expected legitimate numeric title 1984 preserved: %+v", cits[2])
	}
	if cits[3].Cited || cits[3].Index != 0 || cits[3].Title != "" || cits[3].Site != "pkg.go.dev" {
		t.Fatalf("unexpected consulted citation: %+v", cits[3])
	}
	if len(warns) == 0 || !strings.Contains(warns[0], "skipped citation") {
		t.Fatalf("expected warning for unsafe URL, got %v", warns)
	}
}

func TestCitationIndexWithMatchKeyDedupsAliasesAndIsolatesNamespaces(t *testing.T) {
	pub := time.Date(2026, 11, 25, 18, 0, 0, 0, time.UTC)
	idx := NewCitationIndex("xai").WithMatchKey(func(rawURL string) string {
		if strings.Contains(rawURL, "/status/123") {
			return "xpost:123"
		}
		if strings.Contains(rawURL, "/status/456") {
			return "xpost:456"
		}
		// 故意返回与下方普通 URL 的 urlnorm.Key 字面相同的值，验证别名命名空间隔离不误合并。
		if strings.Contains(rawURL, "/collide") {
			return "go.dev/doc"
		}
		return ""
	})

	n1, ok1 := idx.Assign("https://x.com/golang/status/123", "1", "", "", "x", nil)
	n1Alias, okAlias := idx.Assign("https://x.com/i/status/123?utm_source=xai", "Go Release Post", "", "", "x", nil)
	if !ok1 || !okAlias || n1 != 1 || n1Alias != 1 {
		t.Fatalf("expected alias Assign reuse index 1, got (%d,%v) and (%d,%v)", n1, ok1, n1Alias, okAlias)
	}
	idx.AddConsulted("https://twitter.com/i/web/status/123", "", "X", "post snippet", "x", &pub)
	idx.AddConsulted("https://x.com/i/status/456", "", "", "", "x", nil)
	idx.AddConsulted("https://x.com/user/status/456?utm_medium=share", "Consulted Title", "", "", "x", nil)

	n2, ok2 := idx.Assign("https://example.org/collide", "Collide Alias", "", "", "web", nil)
	n3, ok3 := idx.Assign("https://go.dev/doc", "Go Docs", "", "", "web", nil)
	if !ok2 || !ok3 || n2 != 2 || n3 != 3 {
		t.Fatalf("alias namespace must not collide with urlnorm.Key, got (%d,%v) (%d,%v)", n2, ok2, n3, ok3)
	}

	cits, warns := idx.Finalize()
	if len(warns) != 0 {
		t.Fatalf("unexpected warnings: %v", warns)
	}
	if len(cits) != 4 {
		t.Fatalf("expected 4 deduplicated citations, got %d: %+v", len(cits), cits)
	}
	if !cits[0].Cited || cits[0].Index != 1 || cits[0].URL != "https://x.com/golang/status/123" ||
		cits[0].Title != "Go Release Post" || cits[0].Site != "X" || cits[0].Snippet != "post snippet" || cits[0].Published == nil {
		t.Fatalf("unexpected merged cited entry: %+v", cits[0])
	}
	if cits[3].Cited || cits[3].Index != 0 || cits[3].URL != "https://x.com/i/status/456" || cits[3].Title != "Consulted Title" {
		t.Fatalf("unexpected merged consulted entry: %+v", cits[3])
	}
}

func TestPlaceCitationMarkersAndFenceSafeInlineRewrite(t *testing.T) {
	// 1. 零宽区间在句末插入角标，同位置同编号去重。
	gotZero := PlaceCitationMarkers("你好世界", []CitationSpan{
		{Start: 2, End: 2, Index: 1},
		{Start: 4, End: 4, Index: 1},
		{Start: 4, End: 4, Index: 1},
		{Start: 4, End: 4, Index: 2},
	})
	if gotZero != "你好[1]世界[1][2]" {
		t.Fatalf("PlaceCitationMarkers zero-width = %q", gotZero)
	}

	// 2. 纯内联链接替换为 [N]；重叠的不同编号退化为顺延插入以保留落点，重叠同编号去重；外层紧包单个括号一并清理。
	gotRep := PlaceCitationMarkers("Alpha [[1]](https://a.example) and ([B](https://b.example)) or https://c.example.", []CitationSpan{
		{Start: 6, End: 30, Index: 1},
		{Start: 10, End: 20, Index: 1}, // 重叠同编号自动去重
		{Start: 10, End: 20, Index: 9}, // 重叠异编号顺延至区间末尾，避免悬空引用
		{Start: 36, End: 58, Index: 2}, // 区间仅含 [B](url)，自动吸收外层括号
		{Start: 63, End: 80, Index: 3}, // 裸 URL 替换
	})
	if gotRep != "Alpha [1][9] and [2] or [3]." {
		t.Fatalf("PlaceCitationMarkers replace = %q", gotRep)
	}

	// 3. 整句包含 Markdown 链接时严禁删除整句正文，必须在区间末尾追加角标。
	sentence := "Go 1.27 详见 [Go Blog](https://go.dev/blog/go1.27) 发布说明。"
	gotSentence := PlaceCitationMarkers(sentence, []CitationSpan{
		{Start: 0, End: len([]rune(sentence)) - 1, Index: 1},
	})
	wantSentence := "Go 1.27 详见 [Go Blog](https://go.dev/blog/go1.27) 发布说明[1]。"
	if gotSentence != wantSentence {
		t.Fatalf("PlaceCitationMarkers sentence with link = %q, want %q", gotSentence, wantSentence)
	}

	// 4. 含首尾空格/换行的单链接区间仅替换链接本体、保留空白与换行；位于 Markdown 链接目标内的裸 URL 不破坏原链接；双层括号不吞第二层。
	wsRaw := "See [Go](https://go.dev) for details.\n- [Doc](https://pkg.go.dev)\n- Next"
	gotWS := PlaceCitationMarkers(wsRaw, []CitationSpan{
		{Start: 4, End: 25, Index: 1},  // "[Go](https://go.dev) "
		{Start: 40, End: 66, Index: 2}, // "[Doc](https://pkg.go.dev)\n"
	})
	wantWS := "See [1] for details.\n- [2]\n- Next"
	if gotWS != wantWS {
		t.Fatalf("PlaceCitationMarkers whitespace/newline = %q, want %q", gotWS, wantWS)
	}
	mdTarget := "See [Go Docs](https://go.dev) and ((https://pkg.go.dev))."
	gotTarget := PlaceCitationMarkers(mdTarget, []CitationSpan{
		{Start: 14, End: 28, Index: 1}, // 仅框住 Markdown 链接目标中的裸 URL
		{Start: 35, End: 55, Index: 2}, // "(https://pkg.go.dev)" 外层还有第二对括号
	})
	wantTarget := "See [Go Docs](https://go.dev)[1] and ([2])."
	if gotTarget != wantTarget {
		t.Fatalf("PlaceCitationMarkers md-target/double-paren = %q, want %q", gotTarget, wantTarget)
	}

	md := "See [[1]](https://go.dev) and [[4]](https://en.wikipedia.org/wiki/Go_(programming_language)).\n```md\n[[2]](https://example.com)\n```\nAlso [[3]](https://pkg.go.dev)."
	idx := NewCitationIndex("demo")
	rewritten := RewriteInlineLinksOutsideFences(md, func(rawURL string) (int, bool) {
		return idx.Assign(rawURL, "", "", "", "web", nil)
	})
	if !strings.Contains(rewritten, "See [1] and [2].") || !strings.Contains(rewritten, "[[2]](https://example.com)") || !strings.Contains(rewritten, "Also [3].") {
		t.Fatalf("unexpected fence-safe rewrite:\n%s", rewritten)
	}
	cits, _ := idx.Finalize()
	if len(cits) != 3 || cits[1].URL != "https://en.wikipedia.org/wiki/Go_(programming_language)" {
		t.Fatalf("parenthesized URL truncated during rewrite: %+v", cits)
	}

	now := time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)
	if p := BuildDatedSystemPrompt(now, ""); p != "Current date: 2026-11-28 (UTC). "+DefaultWebAnswerSystemPrompt {
		t.Fatalf("dated default prompt drifted from DefaultWebAnswerSystemPrompt: got %q", p)
	}
	if p := BuildDatedSystemPrompt(now, "fetched web pages, search snippets, and X posts"); !strings.Contains(p, "2026-11-28 (UTC)") || !strings.Contains(p, "X posts") {
		t.Fatalf("unexpected custom dated prompt: %q", p)
	}
}
