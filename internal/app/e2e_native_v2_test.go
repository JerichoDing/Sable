package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sable/internal/orchestration/automation"
	"sable/internal/pi"
	"sable/internal/planning"
	"sable/internal/protocol"
	"sable/internal/services/settings"
	"sable/internal/vault"
)

// TestE2ENativeBridgeV2PlanningVaultAutomationRealSidecar exercises the real
// compiled Pi sidecar calling Go NativeBridge v2 hosts for planning, vault,
// and automation end-to-end inside a real Pi SDK session.
func TestE2ENativeBridgeV2PlanningVaultAutomationRealSidecar(t *testing.T) {
	if _, err := os.Stat(filepath.Join("..", "..", "sidecar", "dist", "pi-sidecar")); err != nil && os.Getenv("MYGO_PI_SIDECAR") == "" {
		t.Skip("sidecar/dist/pi-sidecar not built; run scripts/e2e.sh")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")

	// Fake OpenAI SSE server driving 3 real NativeBridge v2 tool calls in sequence.
	var step atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := step.Add(1)
		var delta map[string]any
		finish := "stop"
		switch n {
		case 1:
			delta = map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "nb-plan-1", "type": "function",
				"function": map[string]string{
					"name":      "planning_create_todo",
					"arguments": `{"title":"E2E NativeBridge Todo"}`,
				},
			}}}
			finish = "tool_calls"
		case 2:
			delta = map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "nb-vault-2", "type": "function",
				"function": map[string]string{
					"name":      "vault_open",
					"arguments": `{"relativePath":"Notes/E2E.md"}`,
				},
			}}}
			finish = "tool_calls"
		case 3:
			delta = map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "nb-auto-3", "type": "function",
				"function": map[string]string{
					"name":      "list_automations",
					"arguments": `{}`,
				},
			}}}
			finish = "tool_calls"
		default:
			delta = map[string]any{"content": "NATIVE_V2_E2E_OK"}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := func(d any, fin any) string {
			b, _ := json.Marshal(map[string]any{
				"id": "e2e-nv2", "object": "chat.completion.chunk",
				"choices": []any{map[string]any{"index": 0, "delta": d, "finish_reason": fin}},
			})
			return "data: " + string(b) + "\n\n"
		}
		fmt.Fprint(w, chunk(delta, nil))
		fmt.Fprint(w, chunk(map[string]any{}, finish))
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	model := map[string]any{"providers": map[string]any{"e2e": map[string]any{
		"baseUrl": server.URL + "/v1", "api": "openai-completions", "apiKey": "test-key",
		"models": []any{map[string]any{
			"id": "local", "name": "E2E fixture", "reasoning": false,
			"input": []string{"text"}, "contextWindow": 32000, "maxTokens": 1000,
			"cost": map[string]int{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0},
		}},
	}}}
	modelData, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	agentDir := filepath.Join(settings.DataRoot(home), "agent")
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "models.json"), modelData, 0o600); err != nil {
		t.Fatal(err)
	}

	// Prepare local Vault and Go hosts (planning.db, vault, automation.db).
	projectRoot := t.TempDir()
	vaultDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(vaultDir, ".obsidian"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(vaultDir, "Notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultDir, "Notes", "E2E.md"), []byte("# E2E Vault Note\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newDialogTestApp()
	a.projectRoot = projectRoot
	a.planDBPath = filepath.Join(t.TempDir(), "planning.db")
	a.vaultDataDir = t.TempDir()
	a.autoDBPath = filepath.Join(t.TempDir(), "automation.db")
	t.Cleanup(func() {
		a.closePlanningServices()
		a.closeVaultServices()
		a.closeOrchestrationServices()
	})

	planSvc, planHost, _ := a.planningHost()
	if planSvc == nil || planHost == nil {
		t.Fatal("planning host unavailable")
	}
	vaultSvc, vaultHost := a.vaultHost()
	if vaultSvc == nil || vaultHost == nil {
		t.Fatal("vault host unavailable")
	}
	if _, _, err := vaultSvc.Configure(vault.VaultConfig{RootPath: vaultDir, DisplayName: "E2E Vault"}); err != nil {
		t.Fatalf("Configure vault: %v", err)
	}
	autoStore, err := automation.Open(context.Background(), a.autoDBPath)
	if err != nil {
		t.Fatalf("automation.Open: %v", err)
	}
	a.autoStore = autoStore
	autoHost := a.automationNativeHost()
	if autoHost == nil {
		t.Fatal("automation native host unavailable")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c, err := pi.Connect(ctx)
	if err != nil {
		t.Fatalf("pi.Connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })

	var vaultOpened atomic.Bool
	if err := c.SetNativeHandler(ctx, []string{"planning", "vault", "automation"}, func(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall) (any, error) {
		switch call.Capability {
		case "planning":
			return planHost.Handle(ctx, scope, call)
		case "vault":
			res, err := vaultHost.Handle(ctx, scope, call)
			if err == nil && call.Action == "open" {
				vaultOpened.Store(true)
			}
			return res, err
		case "automation":
			return autoHost.Handle(ctx, scope, call)
		default:
			return nil, fmt.Errorf("unexpected capability %q", call.Capability)
		}
	}); err != nil {
		t.Fatalf("SetNativeHandler: %v", err)
	}

	planningOn := true
	sess, err := c.CreateSession(ctx, protocol.SessionRequest{
		ProjectRoot:     projectRoot,
		ProjectTrusted:  true,
		Model:           "e2e/local",
		PlanningEnabled: &planningOn,
		Vault:           a.vaultAccessForSessions(),
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	runID := "e2e-nv2-run-1"
	if err := c.Prompt(ctx, protocol.PromptRequest{
		SessionID: sess.SessionID,
		RunID:     runID,
		Text:      "Create a todo, open E2E.md in vault, and list automations.",
	}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}

	var reply strings.Builder
	deadline := time.After(25 * time.Second)
	for {
		select {
		case ev, ok := <-c.Events():
			if !ok {
				t.Fatal("event stream closed before session-end")
			}
			if ev.SessionID != sess.SessionID {
				continue
			}
			if ev.Type == protocol.EventMessageDelta {
				reply.WriteString(ev.Text)
			}
			if ev.Type == protocol.EventSessionEnd {
				if ev.Outcome != "succeeded" {
					t.Fatalf("unexpected outcome=%q error=%q", ev.Outcome, ev.Error)
				}
				goto done
			}
		case <-deadline:
			t.Fatalf("timed out waiting for session-end; steps=%d reply=%q", step.Load(), reply.String())
		}
	}

done:
	if !strings.Contains(reply.String(), "NATIVE_V2_E2E_OK") {
		t.Fatalf("expected NATIVE_V2_E2E_OK in reply, got %q", reply.String())
	}
	todos, err := planSvc.ListTodos(ctx, planning.TodoFilter{})
	if err != nil {
		t.Fatalf("ListTodos: %v", err)
	}
	foundTodo := false
	for _, td := range todos {
		if td.Title == "E2E NativeBridge Todo" {
			foundTodo = true
			break
		}
	}
	if !foundTodo {
		t.Fatalf("planning_create_todo did not persist to planning.db; todos=%+v", todos)
	}
	if !vaultOpened.Load() {
		t.Fatal("vault_open did not invoke Go vault NativeHost")
	}
}
