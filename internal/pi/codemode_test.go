package pi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sable/internal/protocol"
)

// Exercises the ACTUAL compiled single-binary dist/pi-sidecar with >8 MCP tools:
// verifies deferred MCP exposure (token savings), QuickJS codemode worker +
// embedded quickjs.wasm execution through PermissionGate, tool_search dynamic
// loading, and telemetry span recording.
func TestCompiledSidecarDeferredMCPCodemodeAndToolSearch(t *testing.T) {
	root := sidecarFixtureRoot(t)
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")

	var mcpCalls atomic.Int32
	mcpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(202)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2025-11-25",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]string{"name": "big", "version": "1.0"},
				"instructions":    "Large connector exposing 10 fixture tools",
			}
		case "tools/list":
			tools := make([]any, 0, 10)
			for i := 1; i <= 10; i++ {
				tools = append(tools, map[string]any{
					"name":        fmt.Sprintf("tool_%d", i),
					"description": fmt.Sprintf("Fixture tool number %d", i),
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"q": map[string]any{"type": "string"},
						},
					},
				})
			}
			result = map[string]any{"tools": tools}
		case "tools/call":
			mcpCalls.Add(1)
			q, _ := req.Params.Arguments["q"].(string)
			result = map[string]any{
				"content": []any{map[string]string{"type": "text", "text": fmt.Sprintf("RES:%s:%s", req.Params.Name, q)}},
			}
		default:
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer mcpServer.Close()

	var step atomic.Int32
	var seenBatchResult atomic.Bool
	var seenTool9Loaded atomic.Bool
	var turn2Body atomic.Value
	var failedCheck atomic.Value

	modelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawBody, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read", 500)
			return
		}
		var req struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
			Tools json.RawMessage `json:"tools"`
		}
		if err := json.Unmarshal(rawBody, &req); err != nil {
			http.Error(w, "json", 400)
			return
		}
		toolsJSON := string(req.Tools)
		bodyStr := string(rawBody)
		n := step.Add(1)

		var delta map[string]any
		finish := "stop"
		switch n {
		case 1:
			// Turn 1: deferred MCP tools must NOT bloat tools JSON; tool_search + codemode + directory MUST be present.
			if strings.Contains(toolsJSON, "mcp__big__tool_1") || strings.Contains(toolsJSON, "mcp__big__tool_9") {
				failedCheck.Store("deferred MCP tools leaked into initial tools declaration")
			}
			if !strings.Contains(toolsJSON, `"tool_search"`) || !strings.Contains(toolsJSON, `"codemode"`) {
				failedCheck.Store("missing tool_search or codemode in initial tools declaration: " + toolsJSON)
			}
			if !strings.Contains(bodyStr, "mcp__big") {
				failedCheck.Store("missing compact mcp__big directory in system prompt")
			}
			script := strings.Join([]string{
				`const [a, b] = await Promise.all([`,
				`  tools.mcp__big__tool_1({ q: "alpha" }),`,
				`  tools.mcp__big__tool_2({ q: "beta" }),`,
				`]);`,
				`return a + "|" + b;`,
			}, "\n")
			args, _ := json.Marshal(map[string]string{"code": script})
			delta = map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "call-cm-1", "type": "function",
				"function": map[string]string{"name": "codemode", "arguments": string(args)},
			}}}
			finish = "tool_calls"
		case 2:
			for _, m := range req.Messages {
				if m.Role == "tool" {
					turn2Body.Store(string(m.Content))
				}
			}
			if strings.Contains(bodyStr, "RES:tool_1:alpha|RES:tool_2:beta") {
				seenBatchResult.Store(true)
			}
			args, _ := json.Marshal(map[string]any{"query": "tool_9", "limit": 2})
			delta = map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "call-ts-2", "type": "function",
				"function": map[string]string{"name": "tool_search", "arguments": string(args)},
			}}}
			finish = "tool_calls"
		default:
			if strings.Contains(toolsJSON, "mcp__big__tool_9") {
				seenTool9Loaded.Store(true)
			}
			delta = map[string]any{"content": "COMPILED_CODEMODE_OK"}
			finish = "stop"
		}

		chunk := map[string]any{
			"id": "cm-test", "object": "chat.completion.chunk",
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
		}
		data, _ := json.Marshal(chunk)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", data)
	}))
	defer modelServer.Close()

	agentDir := filepath.Join(root, "agent")
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	modelsCfg := map[string]any{
		"providers": map[string]any{
			"cm-test": map[string]any{
				"baseUrl": modelServer.URL + "/v1",
				"api":     "openai-completions",
				"apiKey":  "test-only",
				"models": []any{map[string]any{
					"id": "mock", "name": "mock", "reasoning": false,
					"input": []string{"text"}, "contextWindow": 32000, "maxTokens": 1000,
					"cost": map[string]int{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0},
				}},
			},
		},
	}
	modelsRaw, _ := json.Marshal(modelsCfg)
	if err := os.WriteFile(filepath.Join(agentDir, "models.json"), modelsRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	mcpCfg := map[string]any{
		"servers": map[string]any{
			"big": map[string]any{
				"type":        "http",
				"url":         mcpServer.URL + "/mcp",
				"description": "Big fixture connector",
			},
		},
	}
	mcpRaw, _ := json.Marshal(mcpCfg)
	if err := os.WriteFile(filepath.Join(agentDir, "mcp.json"), mcpRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := connectTestSidecar(t, ctx)
	defer c.Close()

	session, err := c.CreateSession(ctx, protocol.SessionRequest{ProjectRoot: t.TempDir(), Model: "cm-test/mock"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(ctx, protocol.PromptRequest{SessionID: session.SessionID, Text: "Use big connector"}); err != nil {
		t.Fatal(err)
	}

	var perms []string
	var reply strings.Builder
	for {
		select {
		case ev, ok := <-c.Events():
			if !ok {
				t.Fatal("sidecar closed before session-end")
			}
			if ev.Type == protocol.EventPermissionRequest {
				perms = append(perms, ev.ToolName)
				if err := c.ResolvePermission(ctx, protocol.ResolvePermissionRequest{
					SessionID: ev.SessionID,
					RequestID: ev.RequestID,
					Allow:     true,
				}); err != nil {
					t.Fatal(err)
				}
			}
			if ev.Type == protocol.EventMessageDelta {
				reply.WriteString(ev.Text)
			}
			if ev.Type == protocol.EventSessionEnd {
				if ev.Outcome != "succeeded" {
					t.Fatalf("session ended with outcome=%q err=%q", ev.Outcome, ev.Error)
				}
				if msg, ok := failedCheck.Load().(string); ok {
					t.Fatal(msg)
				}
				if !seenBatchResult.Load() {
					t.Fatalf("model did not receive aggregated QuickJS codemode batch result; turn2 body=%v", turn2Body.Load())
				}
				if !seenTool9Loaded.Load() {
					t.Fatal("tool_search did not load mcp__big__tool_9 for subsequent turn")
				}
				if mcpCalls.Load() != 2 {
					t.Fatalf("expected 2 MCP calls from codemode batch, got %d", mcpCalls.Load())
				}
				if len(perms) != 2 {
					t.Fatalf("expected 2 PermissionGate approvals for nested MCP calls, got %v", perms)
				}
				if reply.String() != "COMPILED_CODEMODE_OK" {
					t.Fatalf("unexpected final reply %q", reply.String())
				}
				diag, err := c.TelemetryDiagnostics(ctx, protocol.TelemetryDiagnosticsRequest{Limit: 10})
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(diag.RenderedTraces, "sable.codemode.execute") || !strings.Contains(diag.RenderedTraces, "sable.mcp.tool_call") {
					t.Fatalf("expected codemode and mcp tool_call spans in telemetry:\n%s", diag.RenderedTraces)
				}
				if strings.Contains(diag.RenderedTraces, "alpha") || strings.Contains(diag.RenderedTraces, "beta") {
					t.Fatalf("telemetry trace leaked script arguments/output:\n%s", diag.RenderedTraces)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
