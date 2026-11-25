package pi

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

func TestMemoryPreferencesRPC(t *testing.T) {
	if _, err := sidecarBinPath(); err != nil {
		t.Skipf("sidecar not built: %v", err)
	}
	t.Setenv("PILOT_MEMORY_ROOT", filepath.Join(t.TempDir(), "memory"))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	before, err := c.GetMemoryPreferences(ctx)
	if err != nil || !before.AutoRecall || before.GlobalLimit != 5000 {
		t.Fatalf("prefs=%+v err=%v", before, err)
	}
	next := protocol.MemoryPreferences{AutoRecall: false, GlobalLimit: 7000, ProjectLimit: 12000}
	if saved, err := c.SetMemoryPreferences(ctx, next); err != nil || saved != next {
		t.Fatalf("save=%+v err=%v", saved, err)
	}
	if loaded, err := c.GetMemoryPreferences(ctx); err != nil || loaded != next {
		t.Fatalf("load=%+v err=%v", loaded, err)
	}
	invalid := next
	invalid.GlobalLimit = 1
	if _, err := c.SetMemoryPreferences(ctx, invalid); err == nil {
		t.Fatal("invalid limit accepted")
	}
	if loaded, err := c.GetMemoryPreferences(ctx); err != nil || loaded != next {
		t.Fatal("invalid write changed configuration")
	}
}
