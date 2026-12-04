package app

import (
	"bytes"
	"compress/gzip"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"veri/clikit/storage"
	"veri/internal/core"
)

const (
	diskCacheVersion       = 1
	diskCacheSubdir        = "v1"
	diskCacheKindFetch     = "fetch"
	diskCacheKindSearch    = "search"
	diskCacheMaxEntries    = 256
	diskCacheMaxReadBytes  = 16 << 20 // 16 MiB 解压后上限，防御异常压缩膨胀
	diskCacheStaleTempAge  = 10 * time.Minute
	diskCachePruneInterval = 10 * time.Second
)

var errNotRegularFile = errors.New("cached entry is not a regular file")

type diskCacheRecord struct {
	Version   int            `json:"version"`
	Kind      string         `json:"kind"`
	CreatedAt time.Time      `json:"created_at"`
	ExpiresAt time.Time      `json:"expires_at"`
	Envelope  *core.Envelope `json:"envelope"`
}

func (r *diskCacheRecord) isValid(kind string, now time.Time) bool {
	return r != nil && r.Version == diskCacheVersion && r.Kind == kind && r.Envelope != nil && now.Before(r.ExpiresAt)
}

type diskCache struct {
	mu            sync.Mutex
	rootDir       string
	maxBytes      int64
	maxEntries    int
	logger        *slog.Logger
	now           func() time.Time
	dirReady      bool
	lastPrunedAt  time.Time
	cachedBytes   int64
	cachedEntries int
	pruneScans    int // 供单元测试观测实际目录扫描次数
}

func newDiskCache(rootDir string, maxBytes int64, logger *slog.Logger) *diskCache {
	if strings.TrimSpace(rootDir) == "" || maxBytes <= 0 {
		return nil
	}
	return &diskCache{
		rootDir:    filepath.Clean(rootDir),
		maxBytes:   maxBytes,
		maxEntries: diskCacheMaxEntries,
		logger:     logger,
		now:        time.Now,
	}
}

func (c *diskCache) versionDir() string {
	return filepath.Join(c.rootDir, diskCacheSubdir)
}

func (c *diskCache) entryPath(kind, key string) (string, bool) {
	if !isValidDiskCacheKind(kind) || !isHexSHA256(key) {
		return "", false
	}
	return filepath.Join(c.versionDir(), kind+"-"+key+".json.gz"), true
}

func (c *diskCache) Get(kind, key string) (*core.Envelope, bool) {
	return c.GetWithMaxAge(kind, key, 0)
}

// GetWithMaxAge 读取本地磁盘缓存条目；当 maxAge > 0 时额外校验条目创建时间未超出调用方允许的新鲜度上限。
// 若条目仅超出调用方 maxAge 但尚未超过自身 ExpiresAt，不删除磁盘文件以免误清 CLI 侧仍有效的缓存。
func (c *diskCache) GetWithMaxAge(kind, key string, maxAge time.Duration) (*core.Envelope, bool) {
	if c == nil || c.rootDir == "" {
		return nil, false
	}
	if !isRegularDirNoFollow(c.rootDir) || !isRegularDirNoFollow(c.versionDir()) {
		return nil, false
	}
	path, ok := c.entryPath(kind, key)
	if !ok {
		return nil, false
	}
	rec, err := readDiskCacheRecord(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errNotRegularFile) {
			_ = os.Remove(path)
		}
		return nil, false
	}
	now := c.now()
	if !rec.isValid(kind, now) {
		_ = os.Remove(path)
		return nil, false
	}
	if maxAge > 0 && !rec.CreatedAt.IsZero() && !now.Before(rec.CreatedAt.Add(maxAge)) {
		return nil, false
	}
	_ = os.Chtimes(path, now, now)
	return rec.Envelope, true
}

func (c *diskCache) Set(kind, key string, env *core.Envelope, ttl time.Duration) {
	if c == nil || c.rootDir == "" || env == nil || ttl <= 0 {
		return
	}
	path, ok := c.entryPath(kind, key)
	if !ok {
		return
	}
	now := c.now()
	rec := diskCacheRecord{
		Version:   diskCacheVersion,
		Kind:      kind,
		CreatedAt: now.UTC(),
		ExpiresAt: now.Add(ttl).UTC(),
		Envelope:  env,
	}
	compressed, err := encodeDiskCacheRecord(&rec)
	if err != nil {
		return
	}
	if int64(len(compressed)) > c.maxBytes {
		_ = os.Remove(path)
		return
	}
	if err := c.ensureCacheDirs(); err != nil {
		if c.logger != nil {
			c.logger.Debug("disk_cache_dir_prepare_failed", "kind", kind, "err", err)
		}
		return
	}
	if err := storage.WriteFileAtomic(path, compressed, 0o700, 0o600); err != nil {
		if c.logger != nil {
			c.logger.Debug("disk_cache_write_failed", "kind", kind, "err", err)
		}
		return
	}
	_ = os.Chtimes(path, now, now)
	c.maybePrune(now, filepath.Base(path), int64(len(compressed)))
}

// ensureCacheDirs 确保缓存根目录、CACHEDIR.TAG 与 v1 子目录均处于私有加固与免索引状态；
// 热路径仅执行轻量 Lstat 核验，当长驻进程（如 veri mcp）运行期间目录被外部删除时自动重建自愈，
// 若目录或 CACHEDIR.TAG 被替换为符号链接则严格拒绝写入。
func (c *diskCache) ensureCacheDirs() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.dirReady && isRegularDirNoFollow(c.rootDir) &&
		isRegularDirNoFollow(c.versionDir()) &&
		isRegularFileNoFollow(filepath.Join(c.rootDir, storage.CacheDirTagFileName)) {
		return nil
	}
	if err := storage.EnsureCacheDir(c.rootDir); err != nil {
		c.dirReady = false
		return err
	}
	if err := storage.EnsurePrivateDir(c.versionDir()); err != nil {
		c.dirReady = false
		return err
	}
	c.dirReady = true
	return nil
}

func isRegularDirNoFollow(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.IsDir()
}

func isRegularFileNoFollow(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular()
}

type cacheFileMeta struct {
	path    string
	name    string
	size    int64
	modTime time.Time
}

// maybePrune 在同进程首次写盘、预估占用触达上限或超过扫描周期时执行目录淘汰；
// 其余在配额内的连续写入跳过全目录 lstat 扫描，兼顾短命 CLI 严格淘汰与 MCP 批量写盘性能。
func (c *diskCache) maybePrune(now time.Time, protectName string, addedBytes int64) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.lastPrunedAt.IsZero() &&
		!now.Before(c.lastPrunedAt) &&
		now.Sub(c.lastPrunedAt) < diskCachePruneInterval &&
		c.cachedBytes+addedBytes <= c.maxBytes &&
		c.cachedEntries+1 <= c.maxEntries {
		c.cachedBytes += addedBytes
		c.cachedEntries++
		return
	}
	c.pruneLocked(now, protectName)
}

func (c *diskCache) pruneLocked(now time.Time, protectName string) {
	c.pruneScans++
	dir, entries, exists, err := readRegularCacheVersionDir(c.rootDir)
	if err != nil || !exists {
		return
	}

	var files []cacheFileMeta
	var totalBytes int64
	for _, de := range entries {
		if !de.Type().IsRegular() {
			continue
		}
		name := de.Name()
		info, infoErr := de.Info()
		if infoErr != nil {
			continue
		}
		fullPath := filepath.Join(dir, name)
		if isDiskCacheTempFile(name) {
			if now.Sub(info.ModTime()) > diskCacheStaleTempAge {
				_ = os.Remove(fullPath)
			}
			continue
		}
		if _, ok := parseDiskCacheEntryName(name); !ok {
			continue
		}
		sz := max(info.Size(), 0)
		totalBytes += sz
		files = append(files, cacheFileMeta{
			path:    fullPath,
			name:    name,
			size:    sz,
			modTime: info.ModTime(),
		})
	}

	if totalBytes <= c.maxBytes && len(files) <= c.maxEntries {
		c.lastPrunedAt = now
		c.cachedBytes = totalBytes
		c.cachedEntries = len(files)
		return
	}

	slices.SortFunc(files, func(a, b cacheFileMeta) int {
		if a.modTime.Before(b.modTime) {
			return -1
		}
		if a.modTime.After(b.modTime) {
			return 1
		}
		return strings.Compare(a.name, b.name)
	})

	remaining := len(files)
	for _, f := range files {
		if totalBytes <= c.maxBytes && remaining <= c.maxEntries {
			break
		}
		if f.name == protectName {
			continue
		}
		_ = os.Remove(f.path)
		totalBytes = max(totalBytes-f.size, 0)
		remaining--
	}
	c.lastPrunedAt = now
	c.cachedBytes = totalBytes
	c.cachedEntries = remaining
}

func encodeDiskCacheRecord(rec *diskCacheRecord) ([]byte, error) {
	raw, err := json.Marshal(rec)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func readDiskCacheRecord(path string) (*diskCacheRecord, error) {
	cleanPath := filepath.Clean(path)
	f, _, err := storage.OpenRegularFileNoFollow(cleanPath)
	if err != nil {
		if errors.Is(err, os.ErrInvalid) {
			return nil, errNotRegularFile
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer func() { _ = gz.Close() }()

	raw, err := io.ReadAll(io.LimitReader(gz, diskCacheMaxReadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > diskCacheMaxReadBytes {
		return nil, errors.New("cached entry exceeds decompressed size safety limit")
	}
	var rec diskCacheRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, err
	}
	return &rec, nil
}

func isValidDiskCacheKind(kind string) bool {
	return kind == diskCacheKindFetch || kind == diskCacheKindSearch
}

func parseDiskCacheEntryName(name string) (string, bool) {
	const suffix = ".json.gz"
	if !strings.HasSuffix(name, suffix) {
		return "", false
	}
	stem := strings.TrimSuffix(name, suffix)
	kind, hexKey, ok := strings.Cut(stem, "-")
	if !ok || !isValidDiskCacheKind(kind) || !isHexSHA256(hexKey) {
		return "", false
	}
	return kind, true
}

func isDiskCacheTempFile(name string) bool {
	return (strings.HasPrefix(name, "."+diskCacheKindFetch+"-") || strings.HasPrefix(name, "."+diskCacheKindSearch+"-")) &&
		strings.Contains(name, ".tmp-")
}

func isHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
