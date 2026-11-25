package pi

import (
	"context"
	"mygo-pilot/internal/protocol"
	"testing"
	"time"
)

// Real compiled SDK reaches the method-selection prompt without network or
// credentials. Cancel verifies the complete Go/RPC/SDK interaction boundary.
func TestSubscriptionLoginPromptCancelRPC(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	flow, err := c.SubscriptionAuth(ctx, protocol.SubscriptionAuthRequest{Action: "start", ProviderID: "openai-codex"})
	if err != nil {
		t.Fatal(err)
	}
	for flow.Status == "pending" && flow.PromptID == "" {
		flow, err = c.SubscriptionAuth(ctx, protocol.SubscriptionAuthRequest{Action: "status", ProviderID: "openai-codex", FlowID: flow.FlowID})
		if err != nil {
			t.Fatal(err)
		}
	}
	if flow.PromptType != "select" || len(flow.Options) != 2 {
		t.Fatalf("missing SDK method prompt: %+v", flow)
	}
	ended, err := c.SubscriptionAuth(ctx, protocol.SubscriptionAuthRequest{Action: "cancel", ProviderID: "openai-codex", FlowID: flow.FlowID})
	if err != nil || ended.Status != "cancelled" || ended.PromptID != "" {
		t.Fatalf("cancel=%+v error=%v", ended, err)
	}
	// The dropdown requests the browser method directly. The SDK emits its
	// authorization URL locally; no credentials or authorization are submitted.
	flow, err = c.SubscriptionAuth(ctx, protocol.SubscriptionAuthRequest{Action: "start", ProviderID: "openai-codex", LoginMethod: "browser"})
	if err != nil {
		t.Fatal(err)
	}
	for flow.Status == "pending" && flow.URL == "" {
		flow, err = c.SubscriptionAuth(ctx, protocol.SubscriptionAuthRequest{Action: "status", ProviderID: "openai-codex", FlowID: flow.FlowID})
		if err != nil {
			t.Fatal(err)
		}
	}
	if flow.Status != "pending" || flow.URL == "" || flow.PromptType == "select" {
		t.Fatal("browser selection did not reach SDK authorization URL")
	}
	ended, err = c.SubscriptionAuth(ctx, protocol.SubscriptionAuthRequest{Action: "cancel", ProviderID: "openai-codex", FlowID: flow.FlowID})
	if err != nil || ended.Status != "cancelled" {
		t.Fatalf("browser cancel status=%s error=%v", ended.Status, err)
	}
	models, err := c.ListModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range models.Subscriptions {
		if s.LoggedIn {
			t.Fatal("cancel persisted a login")
		}
	}
}
