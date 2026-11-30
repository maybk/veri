package mcpserver

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"veri/internal/app"
	"veri/internal/config"
	"veri/internal/core"
	"veri/internal/spec"
)

func newTestAskApp(t *testing.T, askTOML, serverURL string, withKey bool) *app.App {
	t.Helper()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	var b strings.Builder
	if askTOML != "" {
		b.WriteString(askTOML)
		if !strings.HasSuffix(askTOML, "\n") {
			b.WriteByte('\n')
		}
	}
	if serverURL != "" {
		b.WriteString("[providers.deepseek]\nbase_url = \"" + serverURL + "\"\nask_enabled = true\n")
	}
	if err := os.WriteFile(cfgPath, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadWithEnv(cfgPath, func(k string) string {
		if withKey && k == spec.EnvDeepSeekAPIKey {
			return "sk-mcp-ask-test-key"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("LoadWithEnv: %v", err)
	}
	application, err := app.NewWithStderr(loaded, "0.3.0-test", io.Discard)
	if err != nil {
		t.Fatalf("NewWithStderr: %v", err)
	}
	return application
}

func connectMCPClient(t *testing.T, srv *mcp.Server, onProgress func(*mcp.ProgressNotificationClientRequest)) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	clientOpts := &mcp.ClientOptions{}
	if onProgress != nil {
		clientOpts.ProgressNotificationHandler = func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
			onProgress(req)
		}
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0"}, clientOpts)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestWebAskConditionalRegistration(t *testing.T) {
	cases := []struct {
		name    string
		askTOML string
		withKey bool
		wantAsk bool
	}{
		{name: "disabled by default even with answerer", askTOML: "[providers.deepseek]\nask_enabled = true\n", withKey: true, wantAsk: false},
		{name: "global ask enabled but deepseek ask_enabled defaults false", askTOML: "[ask]\nenabled = true\n", withKey: true, wantAsk: false},
		{name: "global ask enabled but no answerer configured", askTOML: "[ask]\nenabled = true\n[providers.deepseek]\nask_enabled = true\n", withKey: false, wantAsk: false},
		{name: "global ask enabled and answerer available", askTOML: "[ask]\nenabled = true\n[providers.deepseek]\nask_enabled = true\n", withKey: true, wantAsk: true},
		{name: "global ask enabled but mcp override disabled", askTOML: "[ask]\nenabled = true\n[ask.mcp]\nenabled = false\n[providers.deepseek]\nask_enabled = true\n", withKey: true, wantAsk: false},
		{name: "global ask disabled but mcp override enabled", askTOML: "[ask.mcp]\nenabled = true\n[providers.deepseek]\nask_enabled = true\n", withKey: true, wantAsk: true},
		{name: "cli-only override keeps mcp disabled", askTOML: "[ask.cli]\nenabled = true\n[providers.deepseek]\nask_enabled = true\n", withKey: true, wantAsk: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			application := newTestAskApp(t, tc.askTOML, "", tc.withKey)
			srv := New(application, "0.3.0-test")
			cs := connectMCPClient(t, srv, nil)

			listRes, err := cs.ListTools(context.Background(), nil)
			if err != nil {
				t.Fatalf("ListTools: %v", err)
			}
			found := false
			for _, tool := range listRes.Tools {
				if tool.Name == spec.ToolWebAsk {
					found = true
				}
			}
			if found != tc.wantAsk {
				t.Fatalf("web_ask registered = %v, want %v", found, tc.wantAsk)
			}
			initRes := cs.InitializeResult()
			hasAskInstr := initRes != nil && strings.Contains(initRes.Instructions, "Use web_ask")
			if hasAskInstr != tc.wantAsk {
				t.Fatalf("instructions mentions web_ask = %v, want %v (instructions=%q)", hasAskInstr, tc.wantAsk, initRes.Instructions)
			}
		})
	}
}

func TestWebAskCallAndProgressNotifications(t *testing.T) {
	srvHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, ""+
			"data: {\"id\":\"chatcmpl-mcp\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{},\"server_tool_event\":{\"type\":\"call_started\",\"call\":{\"action\":{\"type\":\"search\",\"queries\":[\"go 1.27\"]}}}}]}\n\n"+
			"data: {\"id\":\"chatcmpl-mcp\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Go 1.27 ships json/v2.\"}}]}\n\n"+
			"data: {\"id\":\"chatcmpl-mcp\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"annotations\":[{\"type\":\"url_citation\",\"url_citation\":{\"url\":\"https://go.dev/doc/devel/release\",\"title\":\"Go Releases\",\"start_index\":0,\"end_index\":7}}]},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":20,\"total_tokens\":120}}\n\n"+
			"data: [DONE]\n\n")
	}))
	defer srvHTTP.Close()

	application := newTestAskApp(t, "[ask.mcp]\nenabled = true\n[mcp]\nask_max_chars = 8000\n", srvHTTP.URL, true)
	srv := New(application, "0.3.0-test")

	var mu sync.Mutex
	var progressMsgs []string
	cs := connectMCPClient(t, srv, func(req *mcp.ProgressNotificationClientRequest) {
		mu.Lock()
		defer mu.Unlock()
		if req != nil && req.Params != nil {
			progressMsgs = append(progressMsgs, req.Params.Message)
		}
	})

	params := &mcp.CallToolParams{
		Name: spec.ToolWebAsk,
		Arguments: map[string]any{
			"question": "What is new in Go 1.27?",
			"depth":    "quick",
		},
	}
	params.SetProgressToken("tok-ask-1")

	res, err := cs.CallTool(context.Background(), params)
	if err != nil {
		t.Fatalf("CallTool web_ask: %v", err)
	}
	if res.IsError {
		t.Fatalf("expected OK result, got error: %+v", res.Content)
	}
	if len(res.Content) == 0 {
		t.Fatal("expected text content")
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(tc.Text, "<untrusted_web_content id=") || !strings.Contains(tc.Text, "Go 1.27[1] ships json/v2") {
		t.Fatalf("unexpected text content: %+v", res.Content[0])
	}

	var output AskOutput
	payload, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &output); err != nil || output.Answer == nil || len(output.Answer.Citations) == 0 || !output.Answer.Citations[0].Cited {
		t.Fatalf("structured answer missing cited sources: %+v, %v", output.Answer, err)
	}

	mu.Lock()
	gotProgress := append([]string(nil), progressMsgs...)
	mu.Unlock()
	if !slices.Contains(gotProgress, "searching: go 1.27") || !slices.Contains(gotProgress, "answering") {
		t.Fatalf("expected both searching: go 1.27 and answering progress notifications, got %v", gotProgress)
	}
}

func TestWebAskClientCancelAbortsUpstreamAndPreservesHealth(t *testing.T) {
	started := make(chan struct{}, 4)
	aborted := make(chan struct{}, 4)
	var reqNum atomic.Int32

	srvHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := reqNum.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		if n <= 3 {
			// 前 3 次阻塞等待客户端取消，验证上游被立刻中止且不触发健康熔断器。
			w.WriteHeader(http.StatusOK)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			started <- struct{}{}
			<-r.Context().Done()
			aborted <- struct{}{}
			return
		}
		_, _ = io.WriteString(w, ""+
			"data: {\"id\":\"chatcmpl-ok\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Recovered ok.\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\n"+
			"data: [DONE]\n\n")
	}))
	defer srvHTTP.Close()

	var backupCalls atomic.Int32
	backupSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		backupCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, ""+
			"event: response.completed\n"+
			"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp-backup\",\"model\":\"grok-4.3\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"Backup answer.\"}]}]}}\n\n")
	}))
	defer backupSrv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	cfgBody := fmt.Sprintf("[ask]\nenabled = true\nproviders = [\"deepseek\", \"xai\"]\n[providers.deepseek]\nbase_url = %q\nask_enabled = true\n[providers.xai]\nbase_url = %q\n", srvHTTP.URL, backupSrv.URL)
	if err := os.WriteFile(cfgPath, []byte(cfgBody), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadWithEnv(cfgPath, func(k string) string {
		switch k {
		case spec.EnvDeepSeekAPIKey:
			return "sk-ds-cancel-test"
		case spec.EnvXAIAPIKey:
			return "xai-backup-cancel-test"
		default:
			return ""
		}
	})
	if err != nil {
		t.Fatalf("LoadWithEnv: %v", err)
	}
	application, err := app.NewWithStderr(loaded, "0.3.0-test", io.Discard)
	if err != nil {
		t.Fatalf("app.NewWithStderr: %v", err)
	}
	srv := New(application, "0.3.0-test")
	cs := connectMCPClient(t, srv, nil)

	for range 3 {
		callCtx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, callErr := cs.CallTool(callCtx, &mcp.CallToolParams{
				Name:      spec.ToolWebAsk,
				Arguments: map[string]any{"question": "slow question"},
			})
			done <- callErr
		}()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("upstream did not receive request in time")
		}
		cancel()
		select {
		case <-aborted:
		case <-time.After(3 * time.Second):
			t.Fatal("upstream request was not aborted on client cancel")
		}
		<-done
	}

	// 取消 3 次后再次正常请求，应直接命中 deepseek 成功且不切往备用 xai，证明取消未触发熔断。
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      spec.ToolWebAsk,
		Arguments: map[string]any{"question": "fresh question"},
	})
	if err != nil || res.IsError {
		t.Fatalf("expected healthy call after cancellations, res=%+v err=%v", res, err)
	}
	if backupCalls.Load() != 0 {
		t.Fatalf("expected primary deepseek to remain healthy without failing over to xai, backupCalls=%d", backupCalls.Load())
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(tc.Text, "Recovered ok.") {
		t.Fatalf("unexpected text content after recovery: %+v", res.Content[0])
	}
}

func TestWebAskMaxCharsTruncationPreservesCitations(t *testing.T) {
	longText := strings.Repeat("Go 1.27 adds json/v2 improvements. ", 20)
	srvHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		chunk, _ := json.Marshal(map[string]any{
			"id":    "chatcmpl-trunc",
			"model": "deepseek-flash",
			"choices": []map[string]any{{
				"index": 0,
				"delta": map[string]any{
					"content": longText,
					"annotations": []map[string]any{
						{"type": "url_citation", "url_citation": map[string]any{"url": "https://go.dev/doc/go1.27", "title": "Go 1.27", "start_index": 0, "end_index": 7}},
						{"type": "url_citation", "url_citation": map[string]any{"url": "https://pkg.go.dev/encoding/json/v2", "title": "json/v2", "start_index": 13, "end_index": 20}},
					},
				},
				"finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 50, "completion_tokens": 200, "total_tokens": 250},
		})
		_, _ = io.WriteString(w, "data: "+string(chunk)+"\n\ndata: [DONE]\n\n")
	}))
	defer srvHTTP.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	cfgBody := "[ask]\nenabled = true\n[mcp]\nask_max_chars = 60\n[providers.deepseek]\nbase_url = \"" + srvHTTP.URL + "\"\nask_enabled = true\n"
	if err := os.WriteFile(cfgPath, []byte(cfgBody), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadWithEnv(cfgPath, func(k string) string {
		if k == spec.EnvDeepSeekAPIKey {
			return "sk-mcp-trunc-key"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("LoadWithEnv: %v", err)
	}
	application, err := app.NewWithStderr(loaded, "0.3.0-test", io.Discard)
	if err != nil {
		t.Fatalf("NewWithStderr: %v", err)
	}
	srv := New(application, "0.3.0-test")
	cs := connectMCPClient(t, srv, nil)

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      spec.ToolWebAsk,
		Arguments: map[string]any{"question": "Summarize Go 1.27"},
	})
	if err != nil || res.IsError {
		t.Fatalf("CallTool failed: res=%+v err=%v", res, err)
	}

	rawSC, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structuredContent: %v", err)
	}
	var env core.Envelope
	if err := json.Unmarshal(rawSC, &env); err != nil {
		t.Fatalf("unmarshal structuredContent: %v", err)
	}
	if !env.Meta.Truncated || env.Answer == nil || len(env.Answer.Citations) != 2 {
		t.Fatalf("expected truncated=true with all 2 citations preserved, got meta=%+v answer=%+v", env.Meta, env.Answer)
	}
	if len([]rune(env.Answer.Text)) > 80 {
		t.Fatalf("expected answer text trimmed near budget 60, got %d runes: %q", len([]rune(env.Answer.Text)), env.Answer.Text)
	}

	// 非法输入参数返回 IsError=true 的结构化错误信封（含绕过 Schema 的负 timeout_ms）
	for _, badArgs := range []map[string]any{
		{"question": "q", "depth": "extreme"},
		{"question": "q", "freshness": "invalid-date"},
		{"question": "q", "providers": []string{"brave"}},
	} {
		errRes, callErr := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      spec.ToolWebAsk,
			Arguments: badArgs,
		})
		if callErr != nil || !errRes.IsError {
			t.Fatalf("expected structured tool error for %v, got res=%+v err=%v", badArgs, errRes, callErr)
		}
	}
	for _, badTimeout := range []int{-1000, -10_000_000_000_000, 18_446_744_073_710} {
		if negRes, negOut, err := handleWebAsk(context.Background(), nil, application, spec.TextFormatMarkdown, AskInput{Question: "q", TimeoutMS: badTimeout}); err != nil || !negRes.IsError || negOut.Error == nil || negOut.Error.Code != core.CodeInvalidArgument {
			t.Fatalf("expected invalid timeout_ms=%d rejected in handleWebAsk: res=%+v out=%+v err=%v", badTimeout, negRes, negOut, err)
		}
		if negRes, negOut, err := handleWebSearch(context.Background(), application, spec.TextFormatMarkdown, 5, 20, SearchInput{Query: "q", TimeoutMS: badTimeout}); err != nil || !negRes.IsError || negOut.Error == nil || negOut.Error.Code != core.CodeInvalidArgument {
			t.Fatalf("expected invalid timeout_ms=%d rejected in handleWebSearch: res=%+v out=%+v err=%v", badTimeout, negRes, negOut, err)
		}
		if negRes, negOut, err := handleWebFetch(context.Background(), application, spec.TextFormatMarkdown, FetchInput{URL: "https://go.dev", TimeoutMS: badTimeout}); err != nil || !negRes.IsError || negOut.Error == nil || negOut.Error.Code != core.CodeInvalidArgument {
			t.Fatalf("expected invalid timeout_ms=%d rejected in handleWebFetch: res=%+v out=%+v err=%v", badTimeout, negRes, negOut, err)
		}
	}
	// 批量 web_fetch 传入负 timeout_ms 应在扇出前直接返回单条请求级错误，避免 N 路重复报错。
	if batchRes, batchOut, err := handleWebFetch(context.Background(), application, spec.TextFormatMarkdown, FetchInput{
		URLs:      []string{"https://go.dev", "https://pkg.go.dev"},
		TimeoutMS: -1000,
	}); err != nil || !batchRes.IsError || batchOut.Error == nil || batchOut.Error.Code != core.CodeInvalidArgument || len(batchOut.Pages) != 0 {
		t.Fatalf("expected single request-level error for batch negative timeout_ms: res=%+v out=%+v err=%v", batchRes, batchOut, err)
	}

	// 动态选项：web_ask 描述保持厂商中立，仅在 options Schema 中按已启用源与配置动态暴露厂商参数。
	if strings.Contains(webAskDescription, "X (Twitter)") || strings.Contains(serverAskInstructions, "X (Twitter)") {
		t.Fatalf("web_ask static descriptions must stay provider-neutral: desc=%q instr=%q", webAskDescription, serverAskInstructions)
	}
	if optsDesc := askOptionsDescription([]string{spec.ProviderDeepSeek}, nil); strings.Contains(optsDesc, "xai.") {
		t.Fatalf("deepseek-only ask options should not mention xai: %q", optsDesc)
	}
	if optsDesc := askOptionsDescription([]string{spec.ProviderXAI}, nil); !strings.Contains(optsDesc, "default web,x") || !strings.Contains(optsDesc, "narrows to x") || !strings.Contains(optsDesc, "auto-enables x") {
		t.Fatalf("xai options schema description missing defaults/narrow/auto-enable hint: %q", optsDesc)
	}
	if optsDesc := askOptionsDescription([]string{spec.ProviderXAI}, []string{spec.XAISourceWeb}); !strings.Contains(optsDesc, "default web]") {
		t.Fatalf("xai options schema description should reflect configured sources: %q", optsDesc)
	}
}
