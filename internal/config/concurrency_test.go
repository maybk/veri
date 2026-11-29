package config

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"veri/clikit/credentials"
	"veri/internal/core"
)

func TestAppendVaultKeysConcurrently(t *testing.T) {
	dir := t.TempDir()
	const count = 16
	start := make(chan struct{})
	var workers sync.WaitGroup
	for i := range count {
		workers.Go(func() {
			<-start
			if _, err := SaveVaultKey(dir, "deepseek", fmt.Sprintf("synthetic-value-%d", i), true); err != nil {
				t.Errorf("append %d: %v", i, err)
			}
		})
	}
	close(start)
	workers.Wait()
	got, err := credentials.NewVault(dir).Get("deepseek")
	if err != nil || len(splitKeyList(got)) != count {
		t.Fatalf("persisted %d keys, want %d: %v", len(splitKeyList(got)), count, err)
	}
}

func TestSetConfigValuesConcurrently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	values := map[string]string{
		"ask.enabled":          "true",
		"search.count":         "12",
		"fetch.respect_robots": "true",
		"cache.fetch_ttl":      "6m",
		"network.fake_ip_auto": "false",
		"search.timeout":       "3s",
	}
	start := make(chan struct{})
	var workers sync.WaitGroup
	for key, value := range values {
		workers.Go(func() {
			<-start
			if _, err := SetValue(path, key, value, func(string) string { return "" }); err != nil {
				t.Errorf("set %s: %v", key, err)
			}
		})
	}
	close(start)
	workers.Wait()
	raw, _, _, err := readExistingConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, meta, err := decodeTOML(path, raw)
	if err != nil {
		t.Fatal(err)
	}
	for key := range values {
		if !meta.IsDefined(strings.Split(key, ".")...) {
			t.Errorf("missing %s after concurrent writes", key)
		}
	}
}

func TestVaultBatchConflictMapsToLocalizedRetryableError(t *testing.T) {
	dir := t.TempDir()
	vault := credentials.NewVault(dir)
	if err := vault.Set("deepseek", "sk-latest"); err != nil {
		t.Fatal(err)
	}
	err := saveAndVerifyVaultBatch(vault, dir, map[string]string{"deepseek": "sk-new"}, map[string]string{"deepseek": "sk-stale"})
	se := core.AsError(err)
	if se == nil || se.MsgKey != "err.vault_conflict" || se.HintKey != "hint.vault_conflict" || !se.Retryable {
		t.Fatalf("expected localized retryable vault conflict error, got %+v", se)
	}
}
