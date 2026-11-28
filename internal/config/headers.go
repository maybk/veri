package config

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"veri/clikit/redact"
	"veri/internal/core"
	"veri/internal/spec"
)

// HeaderRefKind 描述自定义请求头外部引用的来源类型。
type HeaderRefKind string

// 自定义请求头外部引用类型与最小脱敏长度常量。
const (
	HeaderRefKindEnv   HeaderRefKind = "env"
	HeaderRefKindVault HeaderRefKind = "vault"

	minCustomSecretScrubBytes = 6
)

// HeaderRefIssue 描述自定义请求头中缺失的外部引用（env: 或 vault:），用于启动告警与 doctor 诊断。
type HeaderRefIssue struct {
	Provider  string        `json:"provider"`
	Header    string        `json:"header"`
	ConfigKey string        `json:"config_key"`
	Ref       string        `json:"ref"`
	Kind      HeaderRefKind `json:"kind"`   // env | vault
	Target    string        `json:"target"` // 环境变量名或 vault 条目名（不含前缀）
}

type headerResolutionResult struct {
	resolved        map[string]map[string]string
	missing         []HeaderRefIssue
	plaintextKeys   []string
	vaultRefsUsedBy map[string][]string
}

var authSchemePrefixes = []string{"bearer ", "basic ", "token ", "digest "}

// resolveProviderCustomHeaders 通过结构体 toml:"custom_headers" 标签泛化解析各 Provider 自定义请求头：
// 1. vault:<name> 从本地加密库 secrets.json 按单值原样读取并纳入全链路脱敏；
// 2. env:VAR_NAME 从进程或 MCP 环境变量读取并纳入全链路脱敏；
// 3. 普通明文直接生效；仅当头名或值疑似敏感凭据时纳入脱敏器与明文审计，避免误伤 X-Title = "veri" 等普通标识。
func resolveProviderCustomHeaders(
	providers *ProvidersConfig,
	vaultSecrets map[string]string,
	getenv func(string) string,
	onSecret func(string),
) (headerResolutionResult, error) {
	res := headerResolutionResult{
		resolved:        make(map[string]map[string]string),
		vaultRefsUsedBy: make(map[string][]string),
	}
	err := walkProviderFields(providers, func(provName, fieldTag string, val reflect.Value) error {
		if fieldTag != "custom_headers" || val.Kind() != reflect.Map || val.Len() == 0 {
			return nil
		}
		hdrMap, ok := reflect.TypeAssert[map[string]string](val)
		if !ok || len(hdrMap) == 0 {
			return nil
		}
		rawNames := slices.Sorted(maps.Keys(hdrMap))
		resolved := make(map[string]string, len(hdrMap))
		for _, rawName := range rawNames {
			name := strings.TrimSpace(rawName)
			trimmed := strings.TrimSpace(hdrMap[rawName])
			configKey := fmt.Sprintf("providers.%s.custom_headers.%s", provName, name)

			switch {
			case IsVaultSecretArg(trimmed):
				canonRef, vaultName, ok := ParseVaultSecretRef(trimmed)
				if !ok {
					continue
				}
				res.vaultRefsUsedBy[canonRef] = appendUnique(res.vaultRefsUsedBy[canonRef], configKey)
				v := strings.TrimSpace(vaultSecrets[canonRef])
				if v == "" {
					res.missing = append(res.missing, HeaderRefIssue{
						Provider:  provName,
						Header:    name,
						ConfigKey: configKey,
						Ref:       canonRef,
						Kind:      HeaderRefKindVault,
						Target:    vaultName,
					})
					continue
				}
				if hasInvalidHeaderControlChar(v) {
					return core.NewError(core.CodeInvalidArgument, fmt.Sprintf("resolved value for %s contains invalid control characters", configKey))
				}
				resolved[name] = v
				emitSecretVariants(v, onSecret)

			case hasEnvRefPrefix(trimmed):
				envName, _, valid := parseEnvRef(trimmed)
				if !valid {
					continue
				}
				v := strings.TrimSpace(getenv(envName))
				if v == "" {
					res.missing = append(res.missing, HeaderRefIssue{
						Provider:  provName,
						Header:    name,
						ConfigKey: configKey,
						Ref:       spec.CredSourceEnvPrefix + envName,
						Kind:      HeaderRefKindEnv,
						Target:    envName,
					})
					continue
				}
				if hasInvalidHeaderControlChar(v) {
					return core.NewError(core.CodeInvalidArgument, fmt.Sprintf("resolved value for %s contains invalid control characters", configKey))
				}
				resolved[name] = v
				emitSecretVariants(v, onSecret)

			default:
				resolved[name] = trimmed
				if isSensitiveCustomHeader(name, trimmed) {
					res.plaintextKeys = append(res.plaintextKeys, configKey)
					emitSecretVariants(trimmed, onSecret)
				} else if urlSecrets := redact.SensitiveURLValues(trimmed); len(urlSecrets) > 0 {
					res.plaintextKeys = append(res.plaintextKeys, configKey)
					for _, secret := range urlSecrets {
						emitSecretVariants(secret, onSecret)
					}
				}
			}
		}
		if len(resolved) > 0 {
			res.resolved[provName] = resolved
		}
		return nil
	})
	if err != nil {
		return headerResolutionResult{}, err
	}
	slices.SortFunc(res.missing, func(a, b HeaderRefIssue) int {
		if c := cmp.Compare(a.ConfigKey, b.ConfigKey); c != 0 {
			return c
		}
		return cmp.Compare(a.Ref, b.Ref)
	})
	slices.Sort(res.plaintextKeys)
	for ref := range res.vaultRefsUsedBy {
		slices.Sort(res.vaultRefsUsedBy[ref])
	}
	return res, nil
}

func validateCustomHeaders(field string, headers map[string]string) error {
	rawNames := slices.Sorted(maps.Keys(headers))
	seenLower := make(map[string]string, len(rawNames))
	for _, rawName := range rawNames {
		if !isValidCustomHeaderName(rawName) {
			return core.NewError(core.CodeInvalidArgument, fmt.Sprintf("invalid or forbidden header name %q in %s", scrubConfigScalar(rawName), field))
		}
		lowerName := strings.ToLower(rawName)
		if prev, dup := seenLower[lowerName]; dup {
			return core.NewError(core.CodeInvalidArgument, fmt.Sprintf("duplicate header name %q (conflicts with %q) in %s", rawName, prev, field))
		}
		seenLower[lowerName] = rawName

		rawVal := headers[rawName]
		if hasInvalidHeaderControlChar(rawVal) {
			return core.NewError(core.CodeInvalidArgument, fmt.Sprintf("header %q in %s must not contain control characters", rawName, field))
		}
		trimmed := strings.TrimSpace(rawVal)
		if trimmed == "" {
			return core.NewError(core.CodeInvalidArgument, fmt.Sprintf("header %q in %s must not be empty", rawName, field))
		}
		if _, hasEnv, valid := parseEnvRef(trimmed); hasEnv {
			if !valid {
				return core.NewError(core.CodeInvalidArgument, fmt.Sprintf("invalid env reference for header %q in %s (expected env:VAR_NAME)", rawName, field))
			}
			continue
		}
		if IsVaultSecretArg(trimmed) {
			if _, _, ok := ParseVaultSecretRef(trimmed); !ok {
				return core.NewError(core.CodeInvalidArgument, fmt.Sprintf("invalid vault reference for header %q in %s (expected vault:<name> using [a-z0-9_-])", rawName, field))
			}
			continue
		}
	}
	return nil
}

// hasInvalidHeaderControlChar 检查 HTTP 头值是否包含 RFC 9110 禁止的 C0 控制字符或 DEL（仅允许 HTAB）。
func hasInvalidHeaderControlChar(s string) bool {
	for i := range len(s) {
		b := s[i]
		if (b < 0x20 && b != '\t') || b == 0x7f {
			return true
		}
	}
	return false
}

// hasAnyControlChar 检查单把 API Key 是否包含任意 ASCII 控制字符或 DEL。
func hasAnyControlChar(s string) bool {
	for i := range len(s) {
		b := s[i]
		if b < 0x20 || b == 0x7f {
			return true
		}
	}
	return false
}

func isValidCustomHeaderName(name string) bool {
	if name == "" {
		return false
	}
	switch strings.ToLower(name) {
	case "authorization", "x-api-key", "host", "content-type", "content-length",
		"transfer-encoding", "accept", "accept-encoding", "connection",
		"proxy-authorization", "te", "trailer", "upgrade":
		return false
	}
	return isASCIIIdentifier(name)
}

func hasEnvRefPrefix(trimmed string) bool {
	prefixLen := len(spec.CredSourceEnvPrefix)
	return len(trimmed) >= prefixLen && strings.EqualFold(trimmed[:prefixLen], spec.CredSourceEnvPrefix)
}

func parseEnvRef(trimmed string) (envName string, hasPrefix, valid bool) {
	if !hasEnvRefPrefix(trimmed) {
		return "", false, false
	}
	candidate := trimmed[len(spec.CredSourceEnvPrefix):]
	if !isValidEnvVarName(candidate) {
		return "", true, false
	}
	return candidate, true, true
}

func isSensitiveCustomHeader(headerName, val string) bool {
	if redact.IsSensitiveHeader(headerName) {
		return true
	}
	if redact.LooksLikeSecret(val) {
		return true
	}
	_, hasScheme := stripAuthSchemePrefix(val)
	return hasScheme
}

func stripAuthSchemePrefix(val string) (string, bool) {
	trimmed := strings.TrimSpace(val)
	lower := strings.ToLower(trimmed)
	for _, prefix := range authSchemePrefixes {
		if strings.HasPrefix(lower, prefix) {
			payload := strings.TrimSpace(trimmed[len(prefix):])
			if payload != "" {
				return payload, true
			}
		}
	}
	return "", false
}

func emitSecretVariants(val string, onSecret func(string)) {
	if onSecret == nil {
		return
	}
	trimmed := strings.TrimSpace(val)
	if len(trimmed) >= minCustomSecretScrubBytes {
		onSecret(trimmed)
	}
	if payload, ok := stripAuthSchemePrefix(trimmed); ok && len(payload) >= minCustomSecretScrubBytes {
		onSecret(payload)
	}
}

func redactCustomHeaderValue(headerName, rawVal string) string {
	v := strings.TrimSpace(rawVal)
	if v == "" {
		return ""
	}
	if canonRef, _, ok := ParseVaultSecretRef(v); ok {
		return canonRef
	}
	if envName, hasEnv, valid := parseEnvRef(v); hasEnv && valid {
		return spec.CredSourceEnvPrefix + envName
	}
	if isSensitiveCustomHeader(headerName, v) {
		return redact.MaskSecret(v)
	}
	if strings.Contains(v, "://") {
		return sanitizeConfigURL(v)
	}
	return v
}

// providerCustomHeadersSnapshot 按结构体 toml:"custom_headers" 标签泛化收集全部非空自定义请求头副本，
// 供配置覆盖视图（--overrides）与编辑前后完整性守卫共享，避免重复反射遍历。
func providerCustomHeadersSnapshot(providers *ProvidersConfig) map[string]map[string]string {
	out := make(map[string]map[string]string)
	_ = walkProviderFields(providers, func(provName, fieldTag string, val reflect.Value) error {
		if fieldTag != "custom_headers" || val.Kind() != reflect.Map || val.Len() == 0 {
			return nil
		}
		if hdrMap, ok := reflect.TypeAssert[map[string]string](val); ok && len(hdrMap) > 0 {
			out[provName] = maps.Clone(hdrMap)
		}
		return nil
	})
	return out
}
