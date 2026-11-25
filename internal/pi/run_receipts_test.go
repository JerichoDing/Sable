package pi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

func TestScopedReceiptSurvivesSidecarKillWithoutRepeatingSDKWork(t *testing.T) {
	root := sidecarFixtureRoot(t)
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-ctx.Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	config := map[string]any{"providers": map[string]any{"receipt-fixture": map[string]any{
		"baseUrl": server.URL + "/v1", "api": "openai-completions", "apiKey": "local-only",
		"models": []any{map[string]any{"id": "local", "name": "Local fixture", "reasoning": false, "input": []string{"text"}, "contextWindow": 32000, "maxTokens": 1000,
			"cost": map[string]int{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0}}}}}}
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "agent")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	scope := protocol.SessionScope{TeamID: "team", BotID: "bot", ContextID: "context"}
	req := protocol.SessionRequest{ProjectRoot: t.TempDir(), Model: "receipt-fixture/local", SessionID: "killed-session", Scope: &scope, ReadOnly: true}
	if _, err := c.CreateSession(ctx, req); err != nil {
		t.Fatal(err)
	}
	prompt := protocol.PromptRequest{SessionID: req.SessionID, RunID: "killed-run", Text: "local pending request"}
	if err := c.Prompt(ctx, prompt); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	query := protocol.RunStatusRequest{ProjectRoot: req.ProjectRoot, Scope: scope, SessionID: req.SessionID, RunID: prompt.RunID}
	before, err := c.RunStatus(ctx, query)
	if err != nil || before.State != "accepted" {
		t.Fatal(before, err)
	}
	// SIGKILL/TerminateProcess, not graceful disconnect: no settlement callback
	// may manufacture a terminal receipt after the provider has started.
	if err := c.(*client).cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	after, err := next.RunStatus(ctx, query)
	if err != nil || after.State != "accepted" {
		t.Fatal("crash invented a terminal", after, err)
	}
	if _, err := next.CreateSession(ctx, req); err != nil {
		t.Fatal(err)
	}
	err = next.Prompt(ctx, prompt)
	var rejected *RPCError
	if !errors.As(err, &rejected) || rejected.Code != -32603 || !strings.Contains(rejected.Message, "runId already accepted") {
		t.Fatalf("expected durable duplicate rejection, got %v", err)
	}
	if calls.Load() != 1 {
		t.Fatal("SDK work repeated", calls.Load())
	}
}
