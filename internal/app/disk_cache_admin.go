package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"veri/clikit/storage"
	"veri/internal/config"
)

// DiskCacheStats 描述本地磁盘缓存目录中的当前有效条目与体积统计。
type DiskCacheStats struct {
	Dir           string `json:"dir"`
	Entries       int    `json:"entries"`
	FetchEntries  int    `json:"fetch_entries"`
	SearchEntries int    `json:"search_entries"`
	SizeBytes     int64  `json:"size_bytes"`
}

// CacheModeInfo 描述 CLI 或 MCP 单一运行形态经父子继承后的生效缓存策略。
type CacheModeInfo struct {
	Enabled    bool   `json:"enabled"`
	FetchTTL   string `json:"fetch_ttl"`
	SearchTTL  string `json:"search_ttl"`
	MaxEntries int    `json:"max_entries,omitzero"`
}

// CacheInfoResult 是 veri cache info [--json] 的统一输出结构。
type CacheInfoResult struct {
	Enabled  bool           `json:"enabled"`
	MaxBytes string         `json:"max_bytes"`
	CLI      CacheModeInfo  `json:"cli"`
	MCP      CacheModeInfo  `json:"mcp"`
	Disk     DiskCacheStats `json:"disk"`
}

// CacheClearResult 是 veri cache clear [--json] 的统一输出结构。
type CacheClearResult struct {
	Dir            string `json:"dir"`
	RemovedEntries int    `json:"removed_entries"`
	FreedBytes     int64  `json:"freed_bytes"`
}

// InspectCache 读取统一缓存策略并统计当前磁盘缓存目录中的有效条目数与占用空间（自动忽略并清理过期/损坏文件）。
func InspectCache(loaded *config.Loaded) (CacheInfoResult, error) {
	if loaded == nil {
		var err error
		loaded, err = config.Load("")
		if err != nil {
			return CacheInfoResult{}, err
		}
	}
	cfg := loaded.Config.Cache
	cliPol := cfg.EffectiveCLI()
	mcpPol := cfg.EffectiveMCP()
	maxBytesRaw, _ := cfg.MaxBytes.MarshalText()

	stats := statDiskCache(loaded.CacheDir, time.Now())
	return CacheInfoResult{
		Enabled:  cfg.Enabled,
		MaxBytes: string(maxBytesRaw),
		CLI: CacheModeInfo{
			Enabled:   cliPol.Enabled,
			FetchTTL:  cliPol.FetchTTL.String(),
			SearchTTL: cliPol.SearchTTL.String(),
		},
		MCP: CacheModeInfo{
			Enabled:    mcpPol.Enabled,
			FetchTTL:   mcpPol.FetchTTL.String(),
			SearchTTL:  mcpPol.SearchTTL.String(),
			MaxEntries: mcpPol.MaxEntries,
		},
		Disk: stats,
	}, nil
}

// ClearDiskCache 仅精准删除 <cacheDir>/v1/ 下符合 veri 缓存文件命名规范的条目与临时文件，
// 拒绝跟随符号链接目录，并保留缓存根目录的 CACHEDIR.TAG，严禁对目录执行无差别递归删除。
func ClearDiskCache(cacheDir string) (CacheClearResult, error) {
	cleanDir := filepath.Clean(strings.TrimSpace(cacheDir))
	res := CacheClearResult{Dir: cleanDir}
	if cleanDir == "" || cleanDir == "." {
		return res, nil
	}
	vDir, entries, exists, err := readRegularCacheVersionDir(cleanDir)
	if err != nil {
		return res, err
	}
	if !exists {
		return res, nil
	}
	for _, de := range entries {
		if !de.Type().IsRegular() {
			continue
		}
		name := de.Name()
		_, isEntry := parseDiskCacheEntryName(name)
		isTemp := isDiskCacheTempFile(name)
		if !isEntry && !isTemp {
			continue
		}
		var sz int64
		if info, infoErr := de.Info(); infoErr == nil && info.Size() > 0 {
			sz = info.Size()
		}
		if rmErr := os.Remove(filepath.Join(vDir, name)); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return res, rmErr
		}
		if isEntry {
			res.RemovedEntries++
			res.FreedBytes += sz
		}
	}
	return res, nil
}

func statDiskCache(cacheDir string, now time.Time) DiskCacheStats {
	cleanDir := filepath.Clean(strings.TrimSpace(cacheDir))
	stats := DiskCacheStats{Dir: cleanDir}
	if cleanDir == "" || cleanDir == "." {
		return stats
	}
	vDir, entries, exists, err := readRegularCacheVersionDir(cleanDir)
	if err != nil || !exists {
		return stats
	}
	for _, de := range entries {
		if !de.Type().IsRegular() {
			continue
		}
		name := de.Name()
		kind, ok := parseDiskCacheEntryName(name)
		if !ok {
			continue
		}
		fullPath := filepath.Join(vDir, name)
		rec, readErr := readDiskCacheRecord(fullPath)
		if readErr != nil {
			if !errors.Is(readErr, os.ErrNotExist) && !errors.Is(readErr, errNotRegularFile) {
				_ = os.Remove(fullPath)
			}
			continue
		}
		if !rec.isValid(kind, now) {
			_ = os.Remove(fullPath)
			continue
		}
		stats.Entries++
		switch kind {
		case diskCacheKindFetch:
			stats.FetchEntries++
		case diskCacheKindSearch:
			stats.SearchEntries++
		}
		if info, infoErr := de.Info(); infoErr == nil && info.Size() > 0 {
			stats.SizeBytes += info.Size()
		}
	}
	return stats
}

func readRegularCacheVersionDir(cleanDir string) (vDir string, entries []os.DirEntry, exists bool, err error) {
	root, _, err := storage.OpenRegularDirNoFollow(cleanDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil, false, nil
		}
		return "", nil, false, err
	}
	_ = root.Close()

	vDir = filepath.Join(cleanDir, diskCacheSubdir)
	d, _, err := storage.OpenRegularDirNoFollow(vDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return vDir, nil, false, nil
		}
		return vDir, nil, false, err
	}
	defer func() { _ = d.Close() }()

	entries, err = d.ReadDir(-1)
	if err != nil {
		return vDir, nil, false, err
	}
	return vDir, entries, true, nil
}
