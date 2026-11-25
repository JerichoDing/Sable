package team

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/services/automation"
)

func TestHostRealSDKBotAutomationGrantEnforced(t *testing.T) {
	for _, allow := range []bool{false, true} {
		t.Run(fmt.Sprint(allow), func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("PI_SIDECAR_SESSION_MODE", "")
			s, _ := fixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			b, err := s.Bot(ctx, "t", "worker")
			if err != nil {
				t.Fatal(err)
			}
			output := filepath.Join(b.ProjectRoot, "automation-evidence.txt")
			var requests atomic.Int32
			localModel(t, s, func(w http.ResponseWriter, r *http.Request) {
				n := requests.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				delta := map[string]any{"content": "Local task finished"}
				finish := "stop"
				if n == 1 {
					args, _ := json.Marshal(map[string]string{"path": output, "content": "scoped automation evidence"})
					delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "write-evidence", "type": "function", "function": map[string]any{"name": "write", "arguments": string(args)}}}}
					finish = "tool_calls"
				}
				data, _ := json.Marshal(map[string]any{"id": "fixture", "object": "chat.completion.chunk", "usage": map[string]any{"prompt_tokens": 30, "completion_tokens": 5, "total_tokens": 35, "prompt_tokens_details": map[string]int{"cached_tokens": 10}}, "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
				fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", data)
			})
			spec := automation.Task{Name: "SDK grant", Prompt: "Write local evidence", Sched: automation.Interval, Minutes: 60}
			if allow {
				spec.Grant = &protocol.AutomationGrant{Roots: []string{b.ProjectRoot}, Tools: []string{"write"}}
			}
			a, err := s.SaveBotAutomation(ctx, "main", BotAutomation{Team: "t", ID: "real-sdk", Bot: "worker", Enabled: true, Spec: spec}, automationNow)
			if err != nil {
				t.Fatal(err)
			}
			d := queueAutomationTest(t, s, a, "sdk")
			client, err := pi.Connect(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			h := NewHost(s, client)
			defer h.Disconnect()
			handoffDrain(t, h)
			for {
				select {
				case event, open := <-client.Events():
					if !open {
						t.Fatal("sidecar closed before terminal")
					}
					if err := h.HandleEvent(event); err != nil {
						t.Fatal(err)
					}
					if event.Type != protocol.EventSessionEnd || event.RunID != d.ID {
						continue
					}
					want := "needs_attention"
					if allow {
						want = "succeeded"
					}
					if event.Outcome != want {
						t.Fatal(event)
					}
					handoffDrain(t, h)
					data, readErr := os.ReadFile(output)
					if allow {
						if readErr != nil || string(data) != "scoped automation evidence" {
							t.Fatal(string(data), readErr)
						}
					} else {
						if !os.IsNotExist(readErr) {
							t.Fatal("unattended write escaped grant", readErr)
						}
						if a = reloadAutomation(t, s, a); a.Enabled || !a.Paused || a.Attention == "" {
							t.Fatal("denied automation kept scheduling", a)
						}
					}
					run, err := s.Run(ctx, "t", d.ID)
					if err != nil {
						t.Fatal(err)
					}
					usagePage, err := s.RunUsagePage(ctx, "t", "main", run.Context, 0, 10)
					if err != nil || len(usagePage) != 1 || usagePage[0].Execution == nil || usagePage[0].Execution.Capabilities == nil || len(usagePage[0].Execution.Capabilities.AdvertisedTools) == 0 || usagePage[0].Automation == nil {
						t.Fatal("missing execution evidence", usagePage, err)
					}
					known, toolResults := 0, 0
					for _, m := range usagePage[0].Execution.Messages {
						if m.Usage != nil && m.Usage.Status == "sdk" {
							known++
							if m.Usage.Input != 20 || m.Usage.Output != 5 || m.Usage.CacheRead != 10 || m.Usage.TotalTokens != 35 {
								t.Fatal("SDK token projection", m.Usage)
							}
						}
						if m.Tool != nil {
							toolResults++
							if m.Tool.Name != "write" || m.Tool.IsError == allow {
								t.Fatal("tool result not recorded", m.Tool)
							}
						}
					}
					if known < 1 || toolResults != 1 {
						t.Fatal("missing model/tool evidence", known, toolResults)
					}
					before := requests.Load()
					handoffDrain(t, h)
					if requests.Load() != before {
						t.Fatal("terminal replay")
					}
					return
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
		})
	}
}
