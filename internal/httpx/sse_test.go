package httpx

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"veri/internal/core"
)

func TestSSEReaderBasicMultilineAndComments(t *testing.T) {
	raw := "\xef\xbb\xbf" +
		": keep-alive\n\n" +
		"event: response.created\r\n" +
		"id: ev-1\r\n" +
		"data: {\"seq\":1}\r\n\r\n" +
		"data: line1\n" +
		"data:  line2\n" +
		"\n" +
		": another comment\r" +
		"data: [DONE]"

	r := NewSSEReader(strings.NewReader(raw), 4096)

	ev1, err := r.Next()
	if err != nil {
		t.Fatalf("ev1: %v", err)
	}
	if ev1.Event != "response.created" || ev1.ID != "ev-1" || string(ev1.Data) != `{"seq":1}` {
		t.Fatalf("unexpected ev1: %+v", ev1)
	}

	ev2, err := r.Next()
	if err != nil {
		t.Fatalf("ev2: %v", err)
	}
	// WHATWG 规范仅剥离冒号后的首个空格，第二个空格必须保留。
	if ev2.Event != "" || ev2.ID != "ev-1" || string(ev2.Data) != "line1\n line2" {
		t.Fatalf("unexpected ev2: %+v", ev2)
	}

	ev3, err := r.Next()
	if err != nil {
		t.Fatalf("ev3: %v", err)
	}
	if string(ev3.Data) != "[DONE]" {
		t.Fatalf("unexpected ev3: %+v", ev3)
	}

	if _, err := r.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected io.EOF, got %v", err)
	}
}

func TestSSEReaderFlushesFinalEventWithoutTrailingBlankLine(t *testing.T) {
	for _, ending := range []string{"", "\n", "\r", "\r\n"} {
		r := NewSSEReader(strings.NewReader("data: first\n\nevent: done\ndata: [DONE]"+ending), 1024)
		if event, err := r.Next(); err != nil || string(event.Data) != "first" {
			t.Fatalf("expected first event, got %+v, %v", event, err)
		}
		if event, err := r.Next(); err != nil || event.Event != "done" || string(event.Data) != "[DONE]" {
			t.Fatalf("final event with %q should flush at EOF, got %+v, %v", ending, event, err)
		}
		if event, err := r.Next(); !errors.Is(err, io.EOF) {
			t.Fatalf("expected io.EOF after flushed event with %q, got %+v, %v", ending, event, err)
		}
	}
}

func TestSSEReaderEmptyDataAndStandaloneCR(t *testing.T) {
	raw := "data:\r\revent: custom\rdata: ok\r\r"
	r := NewSSEReader(strings.NewReader(raw), 1024)

	ev1, err := r.Next()
	if err != nil || len(ev1.Data) != 0 || ev1.Event != "" {
		t.Fatalf("expected empty data event, got %+v err=%v", ev1, err)
	}
	ev2, err := r.Next()
	if err != nil || ev2.Event != "custom" || string(ev2.Data) != "ok" {
		t.Fatalf("expected custom event, got %+v err=%v", ev2, err)
	}
	if _, err := r.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected io.EOF, got %v", err)
	}
}

func TestSSEReaderEnforcesMaxEventBytes(t *testing.T) {
	// 单行超限
	r1 := NewSSEReader(strings.NewReader("data: "+strings.Repeat("a", 200)+"\n\n"), 64)
	if _, err := r1.Next(); core.AsError(err).Code != core.CodeUpstreamBadResponse {
		t.Fatalf("expected single-line oversize error, got %v", err)
	}

	// 多行累计超限
	r2 := NewSSEReader(strings.NewReader("data: "+strings.Repeat("b", 40)+"\ndata: "+strings.Repeat("c", 40)+"\n\n"), 64)
	if _, err := r2.Next(); core.AsError(err).Code != core.CodeUpstreamBadResponse {
		t.Fatalf("expected multiline oversize error, got %v", err)
	}
}

func TestSSEReaderCrossBufferCRLFAndLargePayload(t *testing.T) {
	// 构造跨越 32 KiB bufio 缓冲边界的 CRLF 与大载荷事件，验证块扫描与行缓冲复用正确性。
	payload1 := strings.Repeat("x", sseReaderBufferSize-len("data: "))
	payload2 := strings.Repeat("y", sseReaderBufferSize+1024)
	raw := "data: " + payload1 + "\r\n\r\n" + "event: big\rdata: " + payload2 + "\n\n"

	r := NewSSEReader(strings.NewReader(raw), 256*1024)
	ev1, err := r.Next()
	if err != nil || string(ev1.Data) != payload1 {
		t.Fatalf("ev1 mismatch: len=%d err=%v", len(ev1.Data), err)
	}
	ev2, err := r.Next()
	if err != nil || ev2.Event != "big" || string(ev2.Data) != payload2 {
		t.Fatalf("ev2 mismatch: event=%q len=%d err=%v", ev2.Event, len(ev2.Data), err)
	}
	// 验证复用缓冲不会篡改已返回事件切片。
	if string(ev1.Data) != payload1 {
		t.Fatal("ev1 data was mutated after reading ev2")
	}
	if _, err := r.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected io.EOF, got %v", err)
	}
}

func TestSSEReaderStandaloneCRDoesNotBlockNextEvent(t *testing.T) {
	pr, pw := io.Pipe()
	defer func() { _ = pr.Close() }()
	defer func() { _ = pw.Close() }()

	r := NewSSEReader(pr, DefaultStreamMaxEventBytes)

	type nextRes struct {
		ev  SSEEvent
		err error
	}
	ch := make(chan nextRes, 2)

	// 写入以独立 \r 结尾的事件（不发后续字节也不关闭流），Next() 必须立刻返回，绝不阻塞等待下一 TCP 分片。
	go func() {
		_, _ = io.WriteString(pw, "event: progress\rdata: step1\r\r")
	}()
	go func() {
		ev, err := r.Next()
		ch <- nextRes{ev: ev, err: err}
	}()

	select {
	case res := <-ch:
		if res.err != nil || res.ev.Event != "progress" || string(res.ev.Data) != "step1" {
			t.Fatalf("unexpected first event: ev=%+v err=%v", res.ev, res.err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("SSEReader.Next blocked after standalone CR delimiter")
	}

	// 紧接着补发拆包后的 \n（验证 skipNextLF 吞并它不产生空事件）+ 正常事件并关闭流。
	go func() {
		_, _ = io.WriteString(pw, "\ndata: step2\r\n\r\n")
		_ = pw.Close()
	}()
	ev2, err := r.Next()
	if err != nil || string(ev2.Data) != "step2" {
		t.Fatalf("unexpected second event after split CRLF: ev=%+v err=%v", ev2, err)
	}
	if _, err := r.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected EOF, got %v", err)
	}
}

func BenchmarkSSEReaderLargeEvent(b *testing.B) {
	chunk := strings.Repeat("a", 40*1024)
	raw := "event: delta\ndata: " + chunk + "\n\n" +
		"event: delta\ndata: " + chunk + "\n\n" +
		"event: done\ndata: [DONE]\n\n"
	b.ResetTimer()
	for b.Loop() {
		r := NewSSEReader(strings.NewReader(raw), DefaultStreamMaxEventBytes)
		for {
			_, err := r.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				b.Fatal(err)
			}
		}
	}
}
