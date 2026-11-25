package pi

import (
	"context"
	"testing"

	"mygo-pilot/internal/protocol"
)

func TestScopedHistoryRefusesLegacySidecarBeforeTransportEffects(t *testing.T) {
	// Nil transport deliberately proves no query or native-run cancellation is
	// attempted against an older sidecar that would silently ignore scope.
	c := &client{hello: protocol.Hello{Capabilities: []string{"session-history", "scoped-run-receipts"}}}
	scope := &protocol.SessionScope{TeamID: "t", BotID: "b", ContextID: "c"}
	ctx := context.Background()
	if _, err := c.CreateSession(ctx, protocol.SessionRequest{Scope: scope, BotCapabilities: &protocol.BotCapabilityManifest{BotRevision: 1, Items: []protocol.BotCapability{}}}); err == nil {
		t.Fatal("capability policy silently ignored by older sidecar")
	}
	if _, err := c.SideQuestion(ctx, protocol.SideQuestionRequest{Scope: scope}); err == nil {
		t.Fatal("zero-tool request silently downgraded")
	}
	if err := c.CancelSideQuestion(ctx, protocol.CancelSideQuestionRequest{Scope: scope}); err == nil {
		t.Fatal("side cancellation used a legacy transport")
	}
	if _, err := c.CreateSession(ctx, protocol.SessionRequest{Scope: scope, BotConfig: &protocol.BotConfiguration{Name: "Main", Revision: 1}}); err == nil {
		t.Fatal("Bot configuration silently ignored by older sidecar")
	}
	if _, err := c.ListSessions(ctx, protocol.ListSessionsRequest{Scope: scope}); err == nil {
		t.Fatal("unscoped list fallback")
	}
	if _, err := c.SearchSessions(ctx, protocol.SearchSessionsRequest{Scope: scope}); err == nil {
		t.Fatal("unscoped search fallback")
	}
	if _, err := c.ReadSession(ctx, protocol.ReadSessionRequest{Scope: scope}); err == nil {
		t.Fatal("unscoped read fallback")
	}
	if err := c.SetSessionArchived(ctx, protocol.SetSessionArchivedRequest{Scope: scope}); err == nil {
		t.Fatal("unscoped archive fallback")
	}
	if err := c.DeleteSession(ctx, protocol.DeleteSessionRequest{Scope: scope}); err == nil {
		t.Fatal("unscoped delete fallback")
	}
}
