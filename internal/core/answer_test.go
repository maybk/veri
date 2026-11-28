package core

import (
	"encoding/json/v2"
	"math"
	"strings"
	"testing"
	"time"

	"veri/internal/spec"
)

func TestParseAskDepthAndTicksToMicrosCeil(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want AskDepth
	}{
		{"", AskDepthQuick},
		{" QUICK ", AskDepthQuick},
		{"deep", AskDepthDeep},
	} {
		got, err := ParseAskDepth(tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("ParseAskDepth(%q) = (%q, %v), want %q", tc.raw, got, err, tc.want)
		}
	}
	if _, err := ParseAskDepth("ultra"); err == nil || AsError(err).MsgKey != "err.invalid_depth" {
		t.Fatalf("expected localized invalid_depth error, got %v", err)
	}

	for _, tc := range []struct {
		ticks int64
		want  int64
	}{
		{-10, 0},
		{0, 0},
		{1, 1},
		{10000, 1},
		{10001, 2},
		{480424500, 48043},
		{335487500, 33549},
		{math.MaxInt64, math.MaxInt64/10000 + 1},
	} {
		if got := TicksToMicrosCeil(tc.ticks); got != tc.want {
			t.Fatalf("TicksToMicrosCeil(%d) = %d, want %d", tc.ticks, got, tc.want)
		}
	}
}

func TestSanitizeCitationsAndClone(t *testing.T) {
	shanghai := time.FixedZone("CST", 8*3600)
	pub := time.Date(2026, 11, 24, 10, 0, 0, 0, shanghai)

	raw := []Citation{
		{Index: 0, Title: "Consulted First", URL: "https://go.dev/doc?utm_source=x", Cited: false, Published: &pub},
		{Index: 2, Title: "  Go 1.27\u200b  ", URL: "https://go.dev/blog/go1.27?trk=abc", Site: "Go", Cited: true, Source: " WEB "},
		{Index: 1, Title: "", URL: "https://go.dev/doc", Cited: true},
		{Index: 3, Title: "Evil", URL: "javascript:alert(1)", Cited: true},
		{Index: 0, Title: "Only Consulted", URL: "https://github.com/golang/go", Cited: false},
	}

	stripQuery := func(u string) string {
		before, _, _ := strings.Cut(u, "?")
		return before
	}
	cleaned, warns := SanitizeCitations("deepseek", raw, stripQuery, strings.ToLower)
	if len(warns) != 1 {
		t.Fatalf("expected 1 dropped citation warning, got %v", warns)
	}
	if len(cleaned) != 3 {
		t.Fatalf("expected 3 deduplicated citations, got %+v", cleaned)
	}
	// 已引用在前且按 Index 升序，合并了同规范 URL 的标题与发布时间（转 UTC）
	if !cleaned[0].Cited || cleaned[0].Index != 1 || cleaned[0].URL != "https://go.dev/doc" || cleaned[0].Title != "Consulted First" || cleaned[0].Published == nil || cleaned[0].Published.Location() != time.UTC {
		t.Fatalf("unexpected cleaned[0]: %+v", cleaned[0])
	}
	if !cleaned[1].Cited || cleaned[1].Index != 2 || cleaned[1].Title != "Go 1.27" || cleaned[1].Source != "web" {
		t.Fatalf("unexpected cleaned[1]: %+v", cleaned[1])
	}
	if cleaned[2].Cited || cleaned[2].Index != 0 || cleaned[2].URL != "https://github.com/golang/go" {
		t.Fatalf("unexpected cleaned[2]: %+v", cleaned[2])
	}

	env := &Envelope{
		Schema: spec.SchemaVersion,
		OK:     true,
		Kind:   spec.KindAsk,
		Query:  "What changed in Go 1.27?",
		Answer: &Answer{
			Text:      "Go 1.27 adds generic methods [1].",
			Citations: cleaned,
			Model:     "deepseek-flash",
		},
		Meta: Meta{
			Strategy: "auto",
			Providers: []ProviderReport{{
				Name:   "deepseek",
				Status: ProviderStatusOK,
				Usage: &Usage{
					InputTokens:  1000,
					OutputTokens: 200,
					ToolCalls:    map[string]int{"search": 2},
				},
			}},
			Cost: []Cost{},
		},
	}
	cp := env.Clone()
	cp.Answer.Citations[0].Title = "mutated"
	cp.Meta.Providers[0].Usage.ToolCalls["search"] = 99
	if env.Answer.Citations[0].Title != "Consulted First" || env.Meta.Providers[0].Usage.ToolCalls["search"] != 2 {
		t.Fatal("Envelope.Clone did not deep copy Answer or ProviderReport.Usage")
	}
	if !env.Meta.Providers[0].Usage.HasData() || (&Usage{}).HasData() || (*Usage)(nil).HasData() {
		t.Fatal("Usage.HasData checks failed")
	}

	encoded, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("json.Marshal(ask envelope): %v", err)
	}
	s := string(encoded)
	if !strings.Contains(s, `"answer":{`) || !strings.Contains(s, `"usage":{`) ||
		strings.Contains(s, `"out_of_scope"`) || strings.Contains(s, `"cached_tokens"`) ||
		strings.Contains(s, `"reasoning_tokens"`) || strings.Contains(s, `"results":[`) {
		t.Fatalf("unexpected ask envelope JSON: %s", s)
	}
}
