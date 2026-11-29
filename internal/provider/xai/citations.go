package xai

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"veri/internal/core"
	"veri/internal/spec"
)

var xHandlePattern = regexp.MustCompile("^[A-Za-z0-9_]{1,15}$")

const (
	xSnowflakeEpochMillis = 1288834974657
	// 2010 年 11 月切换前的顺序推文 ID 最高约 2.97e10，Snowflake ID 远大于 1e12；低于此阈值不推算发布时间。
	minXSnowflakeID uint64 = 1_000_000_000_000
)

// xPostID 识别账号路径、无账号路径及子路径指向的同一个 X 帖子 ID。
func xPostID(raw string) (uint64, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Port() != "" {
		return 0, false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return 0, false
	}
	switch strings.ToLower(u.Hostname()) {
	case "x.com", "www.x.com", "mobile.x.com", "twitter.com", "www.twitter.com", "mobile.twitter.com":
	default:
		return 0, false
	}
	owner, rest, ok := strings.Cut(strings.TrimPrefix(strings.TrimSuffix(u.Path, "/"), "/"), "/status/")
	if !ok || owner == "" || (owner != "i/web" && strings.Contains(owner, "/")) || rest == "" {
		return 0, false
	}
	idPart, _, _ := strings.Cut(rest, "/")
	if idPart == "" || idPart[0] < '0' || idPart[0] > '9' {
		return 0, false
	}
	id, err := strconv.ParseUint(idPart, 10, 63)
	return id, id != 0 && err == nil
}

// xPostAliasKey 为 xAI 正文链接与已查阅 X 帖子链接提供同帖身份匹配键（如 /golang/status/<id> 与 /i/status/<id>）。
func xPostAliasKey(rawURL string) string {
	id, ok := xPostID(rawURL)
	if !ok {
		return ""
	}
	return "xpost:" + strconv.FormatUint(id, 10)
}

// verifyPostDates 从 X Snowflake 帖子 ID 提取发布时间，并报告正文引文是否超出请求日期范围。
func verifyPostDates(citations []core.Citation, freshness *core.Freshness) bool {
	citedOutside := false
	for i := range citations {
		c := &citations[i]
		if c.Source != spec.XAISourceX {
			continue
		}
		if c.Published == nil {
			id, ok := xPostID(c.URL)
			if !ok || id < minXSnowflakeID {
				continue
			}
			c.Published = new(time.UnixMilli(int64(id>>22) + xSnowflakeEpochMillis).UTC())
		}
		if !freshness.Contains(*c.Published) {
			c.OutOfScope = true
			citedOutside = citedOutside || c.Cited
		}
	}
	return citedOutside
}
