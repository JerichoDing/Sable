package pi

import (
	"context"
	"mygo-pilot/internal/protocol"
	"testing"
)

func TestScopedMemoryRefusesLegacySidecarBeforeTransport(t *testing.T) {
	c := &client{}
	if _, err := c.QuiesceRun(context.Background(), protocol.QuiesceRunRequest{}); err == nil {
		t.Fatal("quiescence silently downgraded")
	}
	scope := &protocol.MemoryContext{ProjectRoot: t.TempDir(), Scope: protocol.SessionScope{TeamID: "t", BotID: "b", ContextID: "c"}}
	ctx := context.Background()
	if _, err := c.ListMemory(ctx, protocol.ListMemoryRequest{Context: scope}); err == nil {
		t.Fatal("list fallback")
	}
	if _, err := c.ReadMemory(ctx, protocol.ReadMemoryRequest{Context: scope}); err == nil {
		t.Fatal("read fallback")
	}
	if _, err := c.WriteMemory(ctx, protocol.WriteMemoryRequest{Context: scope}); err == nil {
		t.Fatal("write fallback")
	}
	if err := c.ArchiveMemory(ctx, protocol.ArchiveMemoryRequest{Context: scope}); err == nil {
		t.Fatal("archive fallback")
	}
}
