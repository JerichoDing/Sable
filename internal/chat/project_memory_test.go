package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"sable/internal/appenv"
	"sable/internal/pi"
	"sable/internal/protocol"
)

// Only the model is scripted. A normal composer send must supply the policy,
// Pi must execute its tools, and a fresh session must receive the right file.
func TestProjectMemoryFromChat(t *testing.T) {
	if os.Getenv("MYGO_PI_SIDECAR") == "" {
		t.Skip("requires compiled sidecar")
	}
	home, project, other := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SABLE_ENV", "test")
	root := appenv.DataRoot(home)
	t.Setenv("PILOT_MEMORY_ROOT", filepath.Join(root, "memory"))
	t.Setenv("PILOT_DELEGATION_ROOT", root)
	t.Setenv("PILOT_MCP_SECRET_DIR", filepath.Join(root, "secrets"))
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")

	const name = "project-notes.md"
	const original = "Releases use ORCHID."
	const corrected = "Releases use LINDEN."
	const format = "Use metric units."
	const ask = "What are our conventions?"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
				ToolID  string `json:"tool_call_id"`
			}
			Tools []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) == 0 {
			http.Error(w, "invalid request", 400)
			return
		}
		last := body.Messages[len(body.Messages)-1]
		content, system := string(last.Content), string(body.Messages[0].Content)
		// Pi can send the recalled custom message immediately after the user prompt.
		if last.Role == "user" && strings.Contains(content, "[project/"+name+"]") && len(body.Messages) > 1 {
			content = string(body.Messages[len(body.Messages)-2].Content)
		}
		delta, finish := map[string]any{"content": "OK"}, "stop"
		tool := func(id, toolName string, params map[string]string) {
			params["scope"], params["name"] = "project", name
			args, _ := json.Marshal(params)
			delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": id, "type": "function", "function": map[string]string{"name": toolName, "arguments": string(args)}}}}
			finish = "tool_calls"
		}
		switch {
		case len(body.Tools) == 0 && strings.Contains(system, "sidebar title"):
			delta["content"] = "Release conventions"
		case last.Role == "tool" && last.ToolID == "read-for-correction":
			rev := regexp.MustCompile(`rev=([a-f0-9]{12})`).FindStringSubmatch(content)
			if len(rev) == 2 && strings.Contains(content, original) && strings.Contains(content, format) {
				tool("correct", "memory_write", map[string]string{"content": "- " + corrected + "\n- " + format + "\n", "mode": "replace", "rev": rev[1]})
			}
		case last.Role == "user" && strings.Contains(content, ask):
			transcript, _ := json.Marshal(body.Messages)
			if strings.Contains(string(transcript), "[project/"+name+"]") && strings.Contains(string(transcript), corrected) && strings.Contains(string(transcript), format) && !strings.Contains(string(transcript), original) {
				delta["content"] = "LINDEN and metric"
			} else if !strings.Contains(string(transcript), "LINDEN") && !strings.Contains(string(transcript), "ORCHID") && !strings.Contains(string(transcript), format) {
				delta["content"] = "No project conventions"
			}
		case last.Role == "tool" && last.ToolID == "disabled-attempt" && strings.Contains(content, "已关闭对话写入项目记忆"):
			delta["content"] = "Update disabled"
		case last.Role == "user" && strings.Contains(system, "用户已关闭随对话更新项目记忆"):
			// Even a model disregarding the updated policy cannot write via the memory tool.
			tool("disabled-attempt", "memory_write", map[string]string{"content": "Use miles."})
		case last.Role == "user" && strings.Contains(system, "memory_write") && strings.Contains(system, name):
			switch {
			case strings.Contains(content, original):
				tool("add-release", "memory_write", map[string]string{"content": original})
			case strings.Contains(content, format):
				tool("add-units", "memory_write", map[string]string{"content": format})
			case strings.Contains(content, corrected):
				tool("read-for-correction", "memory_read", map[string]string{})
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk, _ := json.Marshal(map[string]any{"id": "project-memory", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	d, c := dialSDKUI(t, ctx, "")
	_, err := c.SetModelsConfig(ctx, protocol.SetModelsConfigRequest{ProviderID: "ui-fixture", ModelID: "local", BaseURL: server.URL + "/v1", API: "openai-completions", APIKey: "local-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	open := func(root string) { d.mount(d.manager.Open(root, "", nil)); d.ready(t) }
	turn := func(text, reply string) { d.send(t, text); d.terminal(t, "succeeded", reply) }
	open(project)
	turn(original, "OK")
	turn(format, "OK")
	turn("Correction: "+corrected, "OK")
	req := protocol.ReadMemoryRequest{ProjectRoot: project, Name: name}
	notes, err := c.ReadMemory(ctx, req)
	if err != nil || notes.Content != "- "+corrected+"\n- "+format+"\n" || len(notes.Versions) != 2 {
		t.Fatalf("live notes=%+v err=%v", notes, err)
	}
	for _, ctxID := range []string{"direct", "group"} {
		scoped := req
		scoped.Context = &protocol.MemoryContext{ProjectRoot: project, Scope: protocol.SessionScope{TeamID: "team", BotID: "bot", ContextID: ctxID}}
		_, err := c.ReadMemory(ctx, scoped)
		var missing *pi.RPCError
		if !errors.As(err, &missing) || missing.Code != -32002 {
			t.Fatalf("scope %s shared ordinary project memory or failed unexpectedly: %v", ctxID, err)
		}
	}
	prefs, err := c.GetMemoryPreferences(ctx)
	if err != nil || !prefs.AutoUpdateProject {
		t.Fatalf("prefs=%+v err=%v", prefs, err)
	}
	prefs.AutoUpdateProject = false
	if _, err = c.SetMemoryPreferences(ctx, prefs); err != nil {
		t.Fatal(err)
	}
	turn("Use miles for this project.", "Update disabled")
	again, err := c.ReadMemory(ctx, req)
	if err != nil || again.Rev != notes.Rev {
		t.Fatalf("disabled update changed notes: %+v %v", again, err)
	}
	open(project)
	turn(ask, "LINDEN and metric")
	open(other)
	turn(ask, "No project conventions")
	files, err := c.ListMemory(ctx, protocol.ListMemoryRequest{ProjectRoot: other})
	if err != nil || len(files.Files) != 0 {
		t.Fatalf("unexpected global or foreign memory: %+v %v", files, err)
	}
}
