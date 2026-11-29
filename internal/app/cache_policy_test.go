package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"veri/internal/config"
	"veri/internal/core"
	"veri/internal/spec"
)

func cachePolicyApp(t *testing.T, baseURL, cacheDir string, timeout time.Duration, mutate ...func(*config.Loaded)) *App {
	t.Helper()
	loaded, err := config.LoadWithEnv(filepath.Join(t.TempDir(), "config.toml"), func(key string) string {
		switch key {
		case spec.EnvDeepSeekAPIKey:
			return "synthetic-key"
		case spec.EnvCacheDir:
			return cacheDir
		default:
			return ""
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	loaded.Config.Providers.DeepSeek.BaseURL = baseURL
	loaded.Config.Cache.SearchTTL.Duration = time.Minute
	loaded.Config.Search.Timeout.Duration = timeout
	loaded.Config.Fetch.Timeout.Duration = timeout
	for _, fn := range mutate {
		fn(loaded)
	}
	a, err := New(loaded, "test")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestCacheSeparatesConfiguredEndpointsAndReadsCurrentTTL(t *testing.T) {
	newEndpoint := func(title string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/v1/tools/search":
				_, _ = w.Write([]byte(`{"results":[{"title":"` + title + `","url":"https://example.com","snippet":"results"}]}`))
			case "/v1/tools/fetch":
				_, _ = w.Write([]byte(`{"title":"` + title + `","content":"An example page with useful text."}`))
			}
		}))
	}
	cacheDir := t.TempDir()
	first, second := newEndpoint("first"), newEndpoint("second")
	defer first.Close()
	defer second.Close()
	search := &core.SearchRequest{Query: "query", Providers: []string{"deepseek"}}
	fetch := &core.FetchRequest{URL: "https://example.com", Providers: []string{"deepseek"}}
	now := time.Now()
	a := cachePolicyApp(t, first.URL, cacheDir, time.Second)
	a.diskCache.now = func() time.Time { return now }
	if out, err := a.Search(t.Context(), search); err != nil || out.Results[0].Title != "first" {
		t.Fatalf("seed search result: %+v %v", out, err)
	}
	if out, err := a.Fetch(t.Context(), fetch); err != nil || out.Page.Title != "first" {
		t.Fatalf("seed fetch result: %+v %v", out, err)
	}
	b := cachePolicyApp(t, second.URL, cacheDir, time.Second)
	if out, err := b.Search(t.Context(), search); err != nil || out.Results[0].Title != "second" || out.Meta.Cached {
		t.Errorf("search returned a stale endpoint result: %+v %v", out, err)
	}
	if out, err := b.Fetch(t.Context(), fetch); err != nil || out.Page.Title != "second" || out.Meta.Cached {
		t.Errorf("fetch returned a stale endpoint result: %+v %v", out, err)
	}
	a.loaded.Config.Cache.SearchTTL.Duration = time.Millisecond
	a.diskCache.now = func() time.Time { return now.Add(20 * time.Millisecond) }
	if out, err := a.Search(t.Context(), search); err != nil || out.Meta.Cached {
		t.Errorf("search returned a result older than current TTL: %+v %v", out, err)
	}

	// 变更仅影响 ask 或调优参数的字段，不应使 search / fetch 缓存误失效。
	a2 := cachePolicyApp(t, first.URL, cacheDir, time.Second, func(loaded *config.Loaded) {
		loaded.Config.Providers.OpenAI.QuickModel = "gpt-5.4-mini"
		loaded.Config.Providers.DeepSeek.QPS = 99
		loaded.Config.Providers.DeepSeek.PriceSearch = "CNY:0.01"
	})
	a2.diskCache.now = func() time.Time { return now }
	if out, err := a2.Fetch(t.Context(), fetch); err != nil || !out.Meta.Cached || out.Page.Title != "first" {
		t.Errorf("unrelated ask/tuning config should not bust fetch cache: %+v %v", out, err)
	}
	if a.baseRouterOpts.FetchTargetIsPrivate == nil {
		t.Error("expected App to wire FetchTargetIsPrivate into router options")
	}
}

func TestMCPDoesNotMergeDifferentUpstreamDeadlines(t *testing.T) {
	for _, kind := range []string{"search", "fetch"} {
		t.Run(kind, func(t *testing.T) {
			started := make(chan struct{}, 2)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				started <- struct{}{}
				select {
				case <-r.Context().Done():
					return
				case <-time.After(250 * time.Millisecond):
				}
				w.Header().Set("Content-Type", "application/json")
				if kind == "search" {
					_, _ = w.Write([]byte(`{"results":[{"title":"Test","url":"https://example.com","snippet":"Test result"}]}`))
				} else {
					_, _ = w.Write([]byte(`{"title":"Test","content":"Article with sufficient content for the test."}`))
				}
			}))
			defer srv.Close()
			a := cachePolicyApp(t, srv.URL, t.TempDir(), 130*time.Millisecond)
			run := func(ctx context.Context, timeout time.Duration) (*core.Envelope, error) {
				if kind == "search" {
					return a.SearchMCP(ctx, &core.SearchRequest{Query: "same", Providers: []string{"deepseek"}, Timeout: timeout})
				}
				return a.FetchMCP(ctx, &core.FetchRequest{URL: "https://example.com", Providers: []string{"deepseek"}, Timeout: timeout})
			}
			done := make(chan error, 1)
			go func() {
				_, err := run(t.Context(), 0)
				done <- err
			}()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("first request did not start")
			}
			got, err := run(t.Context(), time.Second)
			if short := <-done; short == nil || err != nil || !got.OK {
				t.Fatalf("short error=%v long=%+v error=%v", short, got, err)
			}
		})
	}
}
