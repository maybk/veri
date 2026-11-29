package config

import (
	"math"
	"reflect"
	"slices"
	"time"

	"github.com/BurntSushi/toml"
)

// collectUnknownKeys 从 TOML 未解码键列表中提取去重排序后的叶子键路径，避免父表与子键重复展示（空表保留表名）。
func collectUnknownKeys(undecoded []toml.Key) []string {
	if len(undecoded) == 0 {
		return nil
	}
	leaves := make([]string, 0, len(undecoded))
	for i, k := range undecoded {
		if isUndecodedPrefix(k, undecoded, i) {
			continue
		}
		leaves = append(leaves, k.String())
	}
	slices.Sort(leaves)
	return slices.Compact(leaves)
}

func isUndecodedPrefix(prefix toml.Key, all []toml.Key, self int) bool {
	for j, other := range all {
		if j == self || len(other) <= len(prefix) {
			continue
		}
		if slices.Equal(prefix, other[:len(prefix)]) {
			return true
		}
	}
	return false
}

func hasUndecodedAncestor(key toml.Key, all []toml.Key, self int) bool {
	for j, other := range all {
		if j == self || len(other) >= len(key) {
			continue
		}
		if slices.Equal(other, key[:len(other)]) {
			return true
		}
	}
	return false
}

// verifyUnknownKeysPreserved 校验编辑前后 config.toml 中的未知键集合与值完全一致，
// 既保证高版本配置项不被误删或篡改，也防止编辑意外引入新的未知键。
func verifyUnknownKeysPreserved(path, origRaw, edited string, origMeta, newMeta toml.MetaData) error {
	origUndecoded := origMeta.Undecoded()
	newUndecoded := newMeta.Undecoded()
	origLeaves := collectUnknownKeys(origUndecoded)
	newLeaves := collectUnknownKeys(newUndecoded)
	if !slices.Equal(origLeaves, newLeaves) {
		return manualEditError("unknown_keys", path, "unexpected unknown key change during edit")
	}
	if len(origLeaves) == 0 {
		return nil
	}

	var origMap, newMap map[string]any
	if _, err := toml.Decode(origRaw, &origMap); err != nil {
		return invalidTOMLError(path, err)
	}
	if _, err := toml.Decode(edited, &newMap); err != nil {
		return invalidTOMLError(path, err)
	}
	for i, k := range origUndecoded {
		if hasUndecodedAncestor(k, origUndecoded, i) {
			continue
		}
		origVal, okOrig := lookupRawTOMLKey(origMap, k)
		newVal, okNew := lookupRawTOMLKey(newMap, k)
		if !okOrig || !okNew || !tomlValuesEqual(origVal, newVal) {
			return manualEditError(k.String(), path, "unexpected unknown key value change during edit")
		}
	}
	return nil
}

func lookupRawTOMLKey(root map[string]any, key toml.Key) (any, bool) {
	if len(key) == 0 {
		return nil, false
	}
	var cur any = root
	for _, seg := range key {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := m[seg]
		if !exists {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func tomlValuesEqual(a, b any) bool {
	switch va := a.(type) {
	case float64:
		vb, ok := b.(float64)
		return ok && ((math.IsNaN(va) && math.IsNaN(vb)) || va == vb)
	case time.Time:
		vb, ok := b.(time.Time)
		if !ok {
			return false
		}
		_, offA := va.Zone()
		_, offB := vb.Zone()
		return va.Equal(vb) && offA == offB
	case map[string]any:
		vb, ok := b.(map[string]any)
		if !ok || len(va) != len(vb) {
			return false
		}
		for k, elemA := range va {
			elemB, exists := vb[k]
			if !exists || !tomlValuesEqual(elemA, elemB) {
				return false
			}
		}
		return true
	case []map[string]any:
		vb, ok := b.([]map[string]any)
		if !ok || len(va) != len(vb) {
			return false
		}
		for i := range va {
			if !tomlValuesEqual(va[i], vb[i]) {
				return false
			}
		}
		return true
	case []any:
		vb, ok := b.([]any)
		if !ok || len(va) != len(vb) {
			return false
		}
		for i := range va {
			if !tomlValuesEqual(va[i], vb[i]) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(a, b)
	}
}
