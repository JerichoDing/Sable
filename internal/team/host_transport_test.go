package team

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sable/internal/pi"
	"sable/internal/protocol"
	"sable/internal/services/settings"
)

func TestHostRealSDKBotConfigurationChangesBeforeNextRun(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")
	s, _ := fixture(t)
	type capturedPrompt struct{ system, all, effort string }
	prompts := make(chan capturedPrompt, 2)
	localModelWithReasoning(t, s, true, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ReasoningEffort string `json:"reasoning_effort"`
			Messages        []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		var system string
		for _, m := range body.Messages {
			if m.Role == "system" || m.Role == "developer" {
				system += string(m.Content)
			}
		}
		all, _ := json.Marshal(body)
		prompts <- capturedPrompt{system: system, all: string(all), effort: body.ReasoningEffort}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"local response\"},\"finish_reason\":null}]}\n\ndata: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h := NewHost(s, c)
	defer h.Disconnect()
	foreign, err := s.DirectContext(ctx, "t", "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteMemory(ctx, "t", "main", foreign.ID, "global", "user_profile.md", "FOREIGN_BOT_MEMORY", ""); err != nil {
		t.Fatal(err)
	}
	var memoryRev string
	for i, instructions := range []string{"BOT_CONFIG_BEFORE", "BOT_CONFIG_AFTER"} {
		memory, err := h.WriteMemory(ctx, "t", "worker", "c", "global", "user_profile.md", instructions+"_MEMORY", memoryRev)
		if err != nil {
			t.Fatal(err)
		}
		memoryRev = memory.Rev
		b, err := s.Bot(ctx, "t", "worker")
		if err != nil {
			t.Fatal(err)
		}
		b.Instructions = instructions
		if err := s.UpdateBot(ctx, "main", b); err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("config-%d", i)
		effort := []string{"high", "low"}[i]
		if _, err := h.Submit(ctx, "t", "worker", "c", id, id, Prompt{Text: "respond locally", ThinkingLevel: effort}); err != nil {
			t.Fatal(err)
		}
		ended := false
		for !ended {
			select {
			case event, open := <-c.Events():
				if !open {
					t.Fatal("sidecar disconnected")
				}
				if err := h.HandleEvent(event); err != nil {
					t.Fatal(err)
				}
				if event.Type == protocol.EventSessionEnd && event.RunID == id {
					if event.Outcome != "succeeded" {
						t.Fatal(event)
					}
					ended = true
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		select {
		case prompt := <-prompts:
			if prompt.effort != effort {
				t.Fatalf("private Bot model received effort %q, want %q", prompt.effort, effort)
			}
			if !strings.Contains(prompt.all, instructions+"_MEMORY") || strings.Contains(prompt.all, "FOREIGN_BOT_MEMORY") {
				t.Fatal("Bot memory absent or leaked into SDK prompt")
			}
			if !strings.Contains(prompt.system, instructions) {
				t.Fatal("stored Bot instructions did not reach the SDK system message")
			}
			if i == 1 && strings.Contains(prompt.system, "BOT_CONFIG_BEFORE") {
				t.Fatal("stale live Bot instructions remained in the next run")
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

// Real compiled sidecar and authenticated WebSocket, with an offline echo
// adapter. Dropping its terminal delivery exercises receipt reconciliation
// across a new connection, not SDK/model crash recovery.
func TestHostTransportReconcilesLostTerminalWithoutReplay(t *testing.T) {
	testHostLostTerminal(t, false)
}

func TestHostRealSDKReconcilesLostTerminalWithoutReplay(t *testing.T) {
	testHostLostTerminal(t, true)
}

func testHostLostTerminal(t *testing.T, realSDK bool) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PI_SIDECAR_SESSION_MODE", "echo")
	s, _ := fixture(t)
	var requests atomic.Int32
	if realSDK {
		t.Setenv("PI_SIDECAR_SESSION_MODE", "")
		localModel(t, s, func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"local SDK response\"},\"finish_reason\":null}]}\n\ndata: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h := NewHost(s, c)
	defer h.Disconnect()
	if _, err := h.Submit(ctx, "t", "worker", "c", "transport-run", "transport-request", Prompt{Text: "offline fixture"}); err != nil {
		t.Fatal(err)
	}
	// Intentionally consume but do not forward the terminal to Host.
	for {
		select {
		case event, open := <-c.Events():
			if !open {
				t.Fatal("disconnected before terminal")
			}
			if event.Type != protocol.EventSessionEnd {
				continue
			}
			if event.RunID != "transport-run" || event.Outcome != "succeeded" {
				t.Fatal(event)
			}
			goto settled
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
settled:
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if err := h.Disconnect(); err != nil {
		t.Fatal(err)
	}
	r, _ := s.Run(ctx, "t", "transport-run")
	if r.State != "interrupted" {
		t.Fatal(r)
	}
	nextClient, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer nextClient.Close()
	next := NewHost(s, nextClient)
	defer next.Disconnect()
	if err := next.ReconcilePending(ctx); err != nil {
		t.Fatal(err)
	}
	r, err = next.Reconcile(ctx, "t", "worker", "transport-run")
	if err != nil || r.State != "succeeded" {
		t.Fatal(r, err)
	}
	r, err = next.Submit(ctx, "t", "worker", "c", "fresh-id", "transport-request", Prompt{Text: "offline fixture"})
	if err != nil || r.ID != "transport-run" || r.State != "succeeded" {
		t.Fatal("retry did not return original outcome", r, err)
	}
	// No session was opened on the new connection. Querying its durable receipt
	// succeeds without creating an Agent or consuming another prompt.
	binding, err := s.ContextBinding(ctx, "t", "main", "c")
	if err != nil {
		t.Fatal(err)
	}
	if err := nextClient.Prompt(ctx, protocol.PromptRequest{SessionID: binding.SessionID, RunID: "unexpected", Text: "must not run"}); err == nil {
		t.Fatal("reconciliation opened an Agent")
	}
	if realSDK && requests.Load() != 1 {
		t.Fatal("SDK work was repeated", requests.Load())
	}
	if realSDK {
		assertSDKLedger(t, s, "transport-run")
		if _, err := next.ReadHistory(ctx, "t", "stranger", "c", "", 0, 50); !errors.Is(err, ErrForbidden) {
			t.Fatal("unauthorized scoped history", err)
		}
		history, err := next.ReadHistory(ctx, "t", "worker", "c", "", 0, 50)
		if err != nil || history.Total < 2 {
			t.Fatal("scoped SDK history missing", history.Total, err)
		}
		search, err := next.SearchHistory(ctx, "t", "main", "c", "offline fixture", "all", 0, 50)
		if err != nil || search.Total != 1 || search.Sessions[0].ID != binding.SessionID {
			t.Fatal("scoped search", search, err)
		}
		if err := next.SetArchived(ctx, "t", "main", "c", true); err != nil {
			t.Fatal(err)
		}
		active, err := next.ListHistory(ctx, "t", "worker", "c", "active")
		if err != nil || len(active.Sessions) != 0 {
			t.Fatal("archive visibility", active, err)
		}
		archived, err := next.ListHistory(ctx, "t", "worker", "c", "archived")
		if err != nil || len(archived.Sessions) != 1 {
			t.Fatal("archive lost transcript", archived, err)
		}
	}
}

func assertSDKLedger(t *testing.T, s *Store, run string) {
	t.Helper()
	entries := map[string]string{}
	err := filepath.WalkDir(filepath.Join(settings.DataRoot(os.Getenv("HOME")), "agent", "scopes"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".jsonl" {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 4096), 4*1024*1024)
		for scanner.Scan() {
			var entry struct {
				Type    string
				ID      string
				Message struct{ Role string }
			}
			if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
				return err
			}
			if entry.Type == "message" {
				entries[entry.ID] = entry.Message.Role
			}
		}
		return scanner.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.db.Query("SELECT message_id,role,sdk_entry_id FROM message_ledger WHERE team_id='t' AND run_id=?", run)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var id, role, sdk string
		if err := rows.Scan(&id, &role, &sdk); err != nil {
			t.Fatal(err)
		}
		expected := role
		if role == "tool" {
			expected = "toolResult"
		}
		if id != sdk || entries[sdk] != expected {
			t.Fatal("ledger entry missing from SDK JSONL", id, role, sdk)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if count < 2 {
		t.Fatal("SDK user/assistant messages were not recorded", count)
	}
}

func localModel(t *testing.T, s *Store, handler http.HandlerFunc) {
	t.Helper()
	localModelWithReasoning(t, s, false, handler)
}

func localModelWithReasoning(t *testing.T, s *Store, reasoning bool, handler http.HandlerFunc) {
	t.Helper()
	t.Setenv("USERPROFILE", os.Getenv("HOME")) // callers provide a disposable HOME
	t.Setenv("SABLE_ENV", "test")
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	model := map[string]any{"providers": map[string]any{"team-fixture": map[string]any{
		"baseUrl": server.URL + "/v1", "api": "openai-completions", "apiKey": "local-test-only",
		"models": []any{map[string]any{"id": "local", "name": "Local fixture", "reasoning": reasoning, "compat": map[string]bool{"supportsReasoningEffort": reasoning}, "input": []string{"text"}, "contextWindow": 32000, "maxTokens": 1000,
			"cost": map[string]int{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0}}}}}}
	data, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(settings.DataRoot(os.Getenv("HOME")), "agent")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE bots SET model='team-fixture/local' WHERE team_id='t' AND id='worker'"); err != nil {
		t.Fatal(err)
	}
}

func TestHostRealSDKCancellationAndDisconnect(t *testing.T) {
	for _, action := range []string{"cancel", "disconnect"} {
		t.Run(action, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("PI_SIDECAR_SESSION_MODE", "")
			s, _ := fixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			entered := make(chan struct{}, 1)
			var requests atomic.Int32
			localModel(t, s, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				select {
				case entered <- struct{}{}:
				default:
				}
				select {
				case <-r.Context().Done():
				case <-ctx.Done():
				}
			})
			c, err := pi.Connect(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			h := NewHost(s, c)
			defer h.Disconnect()
			if _, err := h.Submit(ctx, "t", "worker", "c", "run", "request", Prompt{Text: "wait for cancellation"}); err != nil {
				t.Fatal(err)
			}
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if action == "cancel" {
				if err := h.Cancel(ctx, "t", "worker", "run"); err != nil {
					t.Fatal(err)
				}
				for {
					select {
					case e, open := <-c.Events():
						if !open {
							t.Fatal("lost terminal")
						}
						if e.Type != protocol.EventSessionEnd {
							continue
						}
						if e.Outcome != "cancelled" {
							t.Fatal(e)
						}
						if err := h.HandleEvent(e); err != nil {
							t.Fatal(err)
						}
						goto stopped
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
				}
			} else {
				if err := h.Disconnect(); err != nil {
					t.Fatal(err)
				}
				if err := c.Close(); err != nil {
					t.Fatal(err)
				}
			}
		stopped:
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
			nextClient, err := pi.Connect(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer nextClient.Close()
			next := NewHost(s, nextClient)
			defer next.Disconnect()
			r, err := next.Reconcile(ctx, "t", "worker", "run")
			if err != nil {
				t.Fatal(err)
			}
			if action == "cancel" && r.State != "cancelled" {
				t.Fatal(r)
			}
			if action == "disconnect" && r.State != "interrupted" {
				t.Fatal("disconnect invented terminal", r)
			}
			if requests.Load() != 1 {
				t.Fatal("SDK repeated work", requests.Load())
			}
		})
	}
}

func TestHostRealSDKExplicitResumeCreatesNewLinkedRun(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")
	s, _ := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	entered := make(chan struct{}, 1)
	var requests atomic.Int32
	localModel(t, s, func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			entered <- struct{}{}
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"resume\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"new response\"},\"finish_reason\":null}]}\n\ndata: {\"id\":\"resume\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	})
	c, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h := NewHost(s, c)
	defer h.Disconnect()
	awaitTerminal := func(run, outcome string) {
		t.Helper()
		for {
			select {
			case e, open := <-c.Events():
				if !open {
					t.Fatal("missing terminal")
				}
				if e.Type != protocol.EventSessionEnd {
					continue
				}
				if e.RunID != run || e.Outcome != outcome {
					t.Fatal(e)
				}
				if err := h.HandleEvent(e); err != nil {
					t.Fatal(err)
				}
				return
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	if _, err := h.Submit(ctx, "t", "worker", "c", "original", "original-request", Prompt{Text: "original request"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := h.Cancel(ctx, "t", "worker", "original"); err != nil {
		t.Fatal(err)
	}
	awaitTerminal("original", "cancelled")
	for i := 0; i < 2; i++ {
		r, err := h.Resume(ctx, "t", "main", "c", "continued", "continue-request", "original", Prompt{Text: "explicit new request"})
		if err != nil || r.ResumeOf != "original" {
			t.Fatal(r, err)
		}
	}
	awaitTerminal("continued", "succeeded")
	old, err := s.Run(ctx, "t", "original")
	if err != nil || old.State != "cancelled" {
		t.Fatal("source terminal changed", old, err)
	}
	if requests.Load() != 2 {
		t.Fatal("resume duplicated SDK work", requests.Load())
	}
	assertSDKLedger(t, s, "continued")
}
