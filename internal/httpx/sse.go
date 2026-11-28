package httpx

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"veri/internal/core"
)

const (
	// DefaultStreamMaxEventBytes 是单条 SSE 事件载荷的默认最大字节上限（1 MiB）。
	DefaultStreamMaxEventBytes int64 = 1 << 20
	// DefaultStreamMaxBytes 是单次 SSE 流累计读取的默认最大字节上限（16 MiB）。
	DefaultStreamMaxBytes int64 = DefaultAPIResponseMaxBytes
	// DefaultStreamIdleTimeout 是流式响应连续无字节到达时的默认空闲超时。
	DefaultStreamIdleTimeout = 90 * time.Second

	sseReaderBufferSize = 32 * 1024
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// SSEEvent 表示一条完整的 Server-Sent Events 事件。
type SSEEvent struct {
	Event string
	Data  []byte
	ID    string
}

// SSEReader 按 WHATWG Server-Sent Events 规范流式解码事件，支持 \r\n、\n、\r 行结束符与单事件字节上限控制。
type SSEReader struct {
	br            *bufio.Reader
	maxEventBytes int64
	stripBOM      bool
	skipNextLF    bool
	lastID        string
	eof           bool
	lineBuf       []byte
	dataBuf       bytes.Buffer
}

// NewSSEReader 构造面向任意 io.Reader 的 SSE 流式解码器。
func NewSSEReader(r io.Reader, maxEventBytes int64) *SSEReader {
	if maxEventBytes <= 0 {
		maxEventBytes = DefaultStreamMaxEventBytes
	}
	return &SSEReader{
		br:            bufio.NewReaderSize(r, sseReaderBufferSize),
		maxEventBytes: maxEventBytes,
		stripBOM:      true,
	}
}

// Next 读取下一条完整事件；流正常耗尽返回 io.EOF，单事件超限时返回 CodeUpstreamBadResponse。
func (s *SSEReader) Next() (SSEEvent, error) {
	if s.eof {
		return SSEEvent{}, io.EOF
	}
	var (
		eventName string
		hasData   bool
	)
	s.dataBuf.Reset()

	for {
		line, err := s.readLine()
		if err != nil && !errors.Is(err, io.EOF) {
			return SSEEvent{}, err
		}
		if s.stripBOM {
			line = bytes.TrimPrefix(line, utf8BOM)
			s.stripBOM = false
		}

		isEOF := errors.Is(err, io.EOF)
		if len(line) == 0 {
			if hasData {
				if isEOF {
					s.eof = true
				}
				return SSEEvent{
					Event: eventName,
					Data:  bytes.Clone(s.dataBuf.Bytes()),
					ID:    s.lastID,
				}, nil
			}
			eventName = ""
			if isEOF {
				s.eof = true
				return SSEEvent{}, io.EOF
			}
			continue
		}

		// 冒号开头的注释行（如 : keep-alive）直接忽略。
		if line[0] != ':' {
			field, val, found := bytes.Cut(line, []byte{':'})
			if found && len(val) > 0 && val[0] == ' ' {
				val = val[1:]
			}
			switch string(field) {
			case "data":
				if hasData {
					s.dataBuf.WriteByte('\n')
				}
				if int64(s.dataBuf.Len())+int64(len(val)) > s.maxEventBytes {
					return SSEEvent{}, core.NewError(
						core.CodeUpstreamBadResponse,
						fmt.Sprintf("SSE event exceeds maximum allowed size (%d bytes)", s.maxEventBytes),
					)
				}
				s.dataBuf.Write(val)
				hasData = true
			case "event":
				eventName = string(val)
			case "id":
				if !bytes.ContainsRune(val, '\x00') {
					s.lastID = string(val)
				}
			}
		}

		if isEOF {
			s.eof = true
			if hasData {
				return SSEEvent{
					Event: eventName,
					Data:  bytes.Clone(s.dataBuf.Bytes()),
					ID:    s.lastID,
				}, nil
			}
			return SSEEvent{}, io.EOF
		}
	}
}

// readLine 按块扫描读取单行（剥离 \r\n、\n 或单独的 \r），复用内部行缓冲并限制单行长度防止内存耗尽。
// 遇到位于缓冲区末尾的 \r 时通过 skipNextLF 延迟消费后续 \n，避免阻塞等待下一个 TCP 分片。
func (s *SSEReader) readLine() ([]byte, error) {
	// 单行预算预留字段前缀（如 "data: "）余量，防止无换行恶意流无限膨胀，同时防 int64 溢出。
	lineLimit := int64(math.MaxInt64)
	if s.maxEventBytes < math.MaxInt64-64 {
		lineLimit = s.maxEventBytes + 64
	}
	s.lineBuf = s.lineBuf[:0]

	for {
		avail := s.br.Buffered()
		if avail == 0 {
			if _, err := s.br.Peek(1); err != nil {
				if s.br.Buffered() == 0 {
					return s.lineBuf, err
				}
			}
			avail = s.br.Buffered()
			if avail == 0 {
				return s.lineBuf, io.EOF
			}
		}

		chunk, _ := s.br.Peek(avail)
		if s.skipNextLF {
			s.skipNextLF = false
			if chunk[0] == '\n' {
				_, _ = s.br.Discard(1)
				continue
			}
		}

		sepIdx := -1
		if nlIdx := bytes.IndexByte(chunk, '\n'); nlIdx >= 0 {
			sepIdx = nlIdx
			if crIdx := bytes.IndexByte(chunk[:nlIdx], '\r'); crIdx >= 0 {
				sepIdx = crIdx
			}
		} else if crIdx := bytes.IndexByte(chunk, '\r'); crIdx >= 0 {
			sepIdx = crIdx
		}

		if sepIdx < 0 {
			if int64(len(s.lineBuf))+int64(len(chunk)) > lineLimit {
				return nil, core.NewError(
					core.CodeUpstreamBadResponse,
					fmt.Sprintf("SSE line exceeds maximum allowed size (%d bytes)", s.maxEventBytes),
				)
			}
			s.lineBuf = append(s.lineBuf, chunk...)
			_, _ = s.br.Discard(len(chunk))
			continue
		}

		if int64(len(s.lineBuf))+int64(sepIdx) > lineLimit {
			return nil, core.NewError(
				core.CodeUpstreamBadResponse,
				fmt.Sprintf("SSE line exceeds maximum allowed size (%d bytes)", s.maxEventBytes),
			)
		}
		s.lineBuf = append(s.lineBuf, chunk[:sepIdx]...)
		sepByte := chunk[sepIdx]
		if sepByte == '\r' {
			if sepIdx+1 < len(chunk) {
				if chunk[sepIdx+1] == '\n' {
					_, _ = s.br.Discard(sepIdx + 2)
				} else {
					_, _ = s.br.Discard(sepIdx + 1)
				}
			} else {
				_, _ = s.br.Discard(sepIdx + 1)
				s.skipNextLF = true
			}
		} else {
			_, _ = s.br.Discard(sepIdx + 1)
		}
		return s.lineBuf, nil
	}
}
