package credentials

import (
	"fmt"
	"sync"
	"testing"
)

func TestVaultConcurrentWritersKeepDistinctEntries(t *testing.T) {
	dir := t.TempDir()
	start := make(chan struct{})
	var workers sync.WaitGroup
	const count = 20
	for i := range count {
		workers.Go(func() {
			vault := NewVault(dir)
			<-start
			if err := vault.Set(fmt.Sprintf("key_%d", i), "synthetic-value"); err != nil {
				t.Errorf("write %d: %v", i, err)
			}
		})
	}
	close(start)
	workers.Wait()
	keys, err := NewVault(dir).ListKeys()
	if err != nil || len(keys) != count {
		t.Fatalf("persisted %d entries, want %d: %v", len(keys), count, err)
	}
}
