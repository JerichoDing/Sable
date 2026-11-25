package chat

import (
	"context"
	"testing"
	"time"

	"sable/internal/protocol"
)

func TestNewSessionCarriesModelDepthSettings(t *testing.T) {
	ch := New("")
	fake := newFakeClient()
	ch.SetVaultAccess(&protocol.VaultAccess{Enabled: true, ActiveRoot: "/tmp/vault", AllowedRoots: []string{"/tmp/vault"}})
	ch.thinkingLevel = "high"
	ch.efficiencyMode = true
	ch.mu.Lock()
	ch.client = fake
	ch.mu.Unlock()
	ch.NewSession()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		fake.mu.Lock()
		n := len(fake.createdReqs)
		fake.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.createdReqs) != 1 {
		t.Fatalf("created requests = %+v", fake.createdReqs)
	}
	req := fake.createdReqs[0]
	if req.Vault == nil || req.Vault.ActiveRoot != "/tmp/vault" || req.ThinkingLevel != "high" || !req.EfficiencyMode {
		t.Fatalf("model depth request = %+v", req)
	}
}

func TestCycleThinkingLevelUsesClientClamp(t *testing.T) {
	ch := New("")
	fake := newFakeClient()
	ch.mu.Lock()
	ch.client = fake
	ch.sessionID = "s-model"
	ch.mu.Unlock()
	ch.CycleThinkingLevel()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && ch.thinkingLevel == "off" {
		time.Sleep(time.Millisecond)
	}
	if ch.thinkingLevel != "minimal" {
		t.Fatalf("thinking level = %q", ch.thinkingLevel)
	}
}

var _ Client = (*fakeClient)(nil)
var _ = context.Background
