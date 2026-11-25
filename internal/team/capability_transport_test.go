package team

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
)

func TestCapabilityRealSDKAssignmentIsolationAndRevocation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")
	s, path := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var mcpStarts, mcpCalls, modelCalls, workerCalls atomic.Int32
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Arguments struct {
					Fail bool `json:"fail"`
				} `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(202)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			mcpStarts.Add(1)
			result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "inspect", "description": "Read fixture evidence", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"fail": map[string]any{"type": "boolean"}}}}}}
		case "tools/call":
			mcpCalls.Add(1)
			result = map[string]any{"content": []any{map[string]string{"type": "text", "text": "CAP_MCP_EVIDENCE"}}, "isError": req.Params.Arguments.Fail}
		default:
			t.Errorf("unexpected MCP method %s", req.Method)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer mcp.Close()
	var skillPath atomic.Value
	skillLocation := regexp.MustCompile(`<location>([^<]+)</location>`)
	localModel(t, s, func(w http.ResponseWriter, r *http.Request) {
		modelCalls.Add(1)
		var body struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
			Tools json.RawMessage `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		user, system := "", ""
		for _, m := range body.Messages {
			if m.Role == "user" {
				user = string(m.Content)
			}
			if m.Role == "system" || m.Role == "developer" {
				json.Unmarshal(m.Content, &system)
			}
		}
		delta := map[string]any{"content": "Fixture completed"}
		finish := "stop"
		if strings.Contains(user, "CAP_WORKER_RUN") {
			if !strings.Contains(string(body.Tools), "mcp_notes_inspect") || !strings.Contains(system, "Assigned summary evidence") {
				t.Error("missing assigned tools/Skill")
			}
			n := workerCalls.Add(1)
			if n < 4 {
				name, args := "mcp_notes_inspect", `{}`
				if n == 3 {
					args = `{"fail":true}`
				}
				if n == 1 {
					matches := skillLocation.FindStringSubmatch(system)
					if len(matches) != 2 {
						t.Error("missing SDK Skill location")
						return
					}
					skillPath.Store(matches[1])
					name = "read"
					raw, _ := json.Marshal(map[string]string{"path": matches[1]})
					args = string(raw)
				} else {
					if raw, _ := json.Marshal(body.Messages); !strings.Contains(string(raw), "CAP_SKILL_EVIDENCE") {
						t.Error("assigned Skill was not read through SDK")
					}
				}
				delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("cap-tool-%d", n), "type": "function", "function": map[string]string{"name": name, "arguments": args}}}}
				finish = "tool_calls"
			}
		} else {
			if strings.Contains(string(body.Tools), "mcp_notes_inspect") || strings.Contains(system, "Assigned summary evidence") {
				t.Error("unassigned capability inherited")
			}
		}
		data, _ := json.Marshal(map[string]any{"id": "fixture", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", data)
	})
	if _, err := s.db.Exec("UPDATE bots SET model='team-fixture/local' WHERE team_id='t' AND id='main'"); err != nil {
		t.Fatal(err)
	}
	saveTestCapability(t, s, "main", CapabilityInput{Team: "t", Name: "notes", Kind: "mcp", Spec: CapabilitySpec{MCP: &protocol.McpServerConfig{Type: "http", URL: mcp.URL}}})
	if err := s.ApproveCapability(ctx, "t", "main", "notes", 1); err != nil {
		t.Fatal(err)
	}
	saveTestCapability(t, s, "main", CapabilityInput{Team: "t", Name: "summary", Kind: "skill", Description: "Assigned summary evidence", Spec: CapabilitySpec{Skill: "# Summary\nCAP_SKILL_EVIDENCE"}})
	assignTestCapabilities(t, s, "worker", "notes", "summary")
	binding, err := s.ContextBinding(ctx, "t", "worker", "c")
	if err != nil {
		t.Fatal(err)
	}
	// No full executable definition is serialized by the product Context.
	encoded, _ := json.Marshal(binding)
	if strings.Contains(string(encoded), mcp.URL) || strings.Contains(string(encoded), "CAP_SKILL_EVIDENCE") {
		t.Fatal("Context exposed definition")
	}
	mainContext, err := s.DirectContext(ctx, "t", "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	client, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	host := NewHost(s, client)
	defer host.Disconnect()
	run := func(actor, contextID, id, prompt string) {
		t.Helper()
		if _, err := host.Submit(ctx, "t", actor, contextID, id, id, Prompt{Text: prompt}); err != nil {
			t.Fatal(err)
		}
		for {
			select {
			case e, open := <-client.Events():
				if !open {
					t.Fatal("sidecar closed")
				}
				if err := host.HandleEvent(e); err != nil {
					t.Fatal(err)
				}
				if e.Type == "permission-request" {
					if e.ToolName != "mcp_notes_inspect" {
						t.Fatalf("unexpected permission %s", e.ToolName)
					}
					if err := client.ResolvePermission(ctx, protocol.ResolvePermissionRequest{SessionID: e.SessionID, RequestID: e.RequestID, Allow: true}); err != nil {
						t.Fatal(err)
					}
				}
				if e.Type == protocol.EventSessionEnd && e.RunID == id {
					if e.Outcome != "succeeded" {
						t.Fatal(e.Outcome, e.Error)
					}
					return
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	run("worker", "c", "assigned-run", "CAP_WORKER_RUN")
	run("main", mainContext.ID, "unassigned-run", "CAP_MAIN_RUN")
	usage, err := s.RunUsagePage(ctx, "t", "worker", "c", 0, 10)
	if err != nil || len(usage) != 1 || usage[0].Execution == nil || usage[0].Execution.Capabilities == nil {
		t.Fatal(usage, err)
	}
	caps := usage[0].Execution.Capabilities
	if caps.BotRevision != binding.BotRevision || len(caps.Assigned) != 2 || caps.Assigned[0] != (protocol.CapabilityRevision{Name: "notes", Kind: "mcp", Revision: 2}) {
		t.Fatal(caps)
	}
	toolSuccess, toolFailure := 0, 0
	for _, m := range usage[0].Execution.Messages {
		if m.Tool != nil && m.Tool.Name == "mcp_notes_inspect" {
			if m.Tool.IsError {
				toolFailure++
			} else {
				toolSuccess++
			}
		}
	}
	if toolSuccess != 1 || toolFailure != 1 || mcpCalls.Load() != 2 {
		t.Fatal("MCP success/error evidence differs from actual results", toolSuccess, toolFailure, mcpCalls.Load())
	}
	assignTestCapabilities(t, s, "worker")
	run("worker", "c", "revoked-run", "CAP_REVOKED_RUN")
	if mcpStarts.Load() != 1 || mcpCalls.Load() != 2 || modelCalls.Load() != 6 {
		t.Fatal(mcpStarts.Load(), mcpCalls.Load(), modelCalls.Load())
	}
	if p, ok := skillPath.Load().(string); !ok {
		t.Fatal("missing Skill read")
	} else if _, err := os.Stat(filepath.Clean(p)); !os.IsNotExist(err) {
		t.Fatal("retired Skill resources remain", err)
	}
	usage, err = s.RunUsagePage(ctx, "t", "worker", "c", 0, 1)
	if err != nil || usage[0].Execution.Capabilities.BotRevision != binding.BotRevision+1 || len(usage[0].Execution.Capabilities.Assigned) != 0 {
		t.Fatal(usage, err)
	}
	if err := host.Disconnect(); err != nil {
		t.Fatal(err)
	}
	client.Close()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	restored, err := reopened.RunUsagePage(ctx, "t", "worker", "c", 0, 10)
	if err != nil || len(restored) != 2 || len(restored[1].Execution.Capabilities.Assigned) != 2 || len(restored[0].Execution.Capabilities.Assigned) != 0 {
		t.Fatal(restored, err)
	}
	if modelCalls.Load() != 6 || mcpCalls.Load() != 2 {
		t.Fatal("reopen replayed work")
	}
	t.Log("6 local model requests; 1 MCP initialization and 2 tool calls (one success, one server error); assignment/revocation receipts survived Store reopen without replay")
}
