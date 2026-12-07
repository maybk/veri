package config

import (
	"os"
	"path/filepath"
	"strings"

	"veri/clikit/storage"
	"veri/internal/spec"
)

// ResolvePath 按三端（macOS / Windows / Linux）统一优先级解析配置文件路径：
// 1. explicitPath（--config）或 $VERI_CONFIG
// 2. $XDG_CONFIG_HOME/veri/config.toml（显式设置 XDG_CONFIG_HOME 时）
// 3. ~/.config/veri/config.toml
func ResolvePath(explicitPath string, getenv func(string) string) (string, error) {
	return storage.ResolveConfigFile(spec.ConfigDirName, spec.ConfigFileName, explicitPath, spec.EnvConfig, getenv)
}

// ResolveDir 返回当前生效的配置文件所在目录（默认 ~/.config/veri）。
func ResolveDir(explicitConfigPath string, getenv func(string) string) (string, error) {
	return storage.ResolveConfigDir(spec.ConfigDirName, spec.ConfigFileName, explicitConfigPath, spec.EnvConfig, getenv)
}

// ResolveSecretsDir 返回当前生效的本地加密凭据目录：
// 1. 显式设置 VERI_SECRETS_DIR 时直接使用该目录（允许自定义 --config 复用共享加密凭据库）
// 2. 否则返回生效配置文件目录下的 secrets/ 子目录（默认 ~/.config/veri/secrets）
func ResolveSecretsDir(explicitConfigPath string, getenv func(string) string) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if raw := strings.TrimSpace(getenv(spec.EnvSecretsDir)); raw != "" {
		return storage.ExpandHome(raw)
	}
	cfgDir, err := ResolveDir(explicitConfigPath, getenv)
	if err != nil {
		return "", err
	}
	return defaultSecretsDirFor(cfgDir), nil
}

func resolveSecretsDirFor(cfgDir string, getenv func(string) string) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if raw := strings.TrimSpace(getenv(spec.EnvSecretsDir)); raw != "" {
		return storage.ExpandHome(raw)
	}
	return defaultSecretsDirFor(cfgDir), nil
}

func defaultSecretsDirFor(cfgDir string) string {
	return filepath.Join(cfgDir, spec.SecretsDirName)
}

// ResolveCacheDir 按跨平台优先级解析磁盘缓存目录（macOS / Linux 默认 ~/.cache/veri，Windows 默认 %LOCALAPPDATA%\veri\cache）。
func ResolveCacheDir(explicitDir string, getenv func(string) string) (string, error) {
	return storage.ResolveCacheDir(spec.ConfigDirName, explicitDir, spec.EnvCacheDir, getenv)
}
