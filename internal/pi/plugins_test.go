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
	"regexp"
	"strings"
	"testing"
	"time"

	"sable/internal/protocol"
)

func TestTransportPluginRPCConfigureAndRead(t *testing.T) {
	sidecarFixtureRoot(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := connectTestSidecar(t, ctx)
	defer c.Close()
	state, err := c.TransportPlugins(ctx, protocol.TransportPluginsRequest{Action: "get"})
	if err != nil {
		t.Fatal(err)
	}
	if !state.Config.Enabled["privacy"] || state.Config.Enabled["call-log"] {
		t.Fatal("invalid defaults")
	}
	state.Config.Enabled["call-log"] = true
	state.Config.Words = []string{"internal-project"}
	saved, err := c.TransportPlugins(ctx, protocol.TransportPluginsRequest{Action: "configure", Config: &state.Config})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Config.Enabled["call-log"] || len(saved.Config.Words) != 1 {
		t.Fatal("config lost at RPC boundary")
	}
	cleared, err := c.TransportPlugins(ctx, protocol.TransportPluginsRequest{Action: "clear", SessionID: "test-session"})
	if err != nil || len(cleared.Logs) != 0 {
		t.Fatalf("clear: %+v %v", cleared, err)
	}
}

// Exercise the compiled Pi session factory, not just the stream wrapper:
// real SDK request -> local HTTP provider -> Go event stream -> log RPC.
func TestTransportPluginRealSessionRoundTrip(t *testing.T) {
	root := sidecarFixtureRoot(t)
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")
	requests := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read", 500)
			return
		}
		requests <- string(body)
		token := regexp.MustCompile(`\{\{PILOT_WORD_[a-f0-9]{24}\}\}`).FindString(string(body))
		if token == "" {
			token = "missing placeholder"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, char := range token {
			chunk := map[string]any{"id": "test", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": string(char)}, "finish_reason": nil}}}
			data, _ := json.Marshal(chunk)
			fmt.Fprintf(w, "data: %s\n\n", data)
		}
		fmt.Fprint(w, "data: {\"id\":\"test\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	models := map[string]any{"providers": map[string]any{"plugin-test": map[string]any{"baseUrl": server.URL + "/v1", "api": "openai-completions", "apiKey": "test-only", "models": []any{map[string]any{"id": "echo", "name": "echo", "reasoning": false, "input": []string{"text"}, "contextWindow": 32000, "maxTokens": 1000, "cost": map[string]int{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0}}}}}}
	dir := filepath.Join(root, "agent")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(models)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := connectTestSidecar(t, ctx)
	defer c.Close()
	secret := "MY_PRIVATE_PROJECT_NAME"
	_, err = c.TransportPlugins(ctx, protocol.TransportPluginsRequest{Action: "configure", Config: &protocol.TransportPluginConfig{Enabled: map[string]bool{"privacy": true, "call-log": true}, Words: []string{secret}}})
	if err != nil {
		t.Fatal(err)
	}
	session, err := c.CreateSession(ctx, protocol.SessionRequest{ProjectRoot: t.TempDir(), Model: "plugin-test/echo", ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(ctx, protocol.PromptRequest{SessionID: session.SessionID, Text: "Echo " + secret}); err != nil {
		t.Fatal(err)
	}
	var reply strings.Builder
	var settled bool
	for {
		select {
		case event, ok := <-c.Events():
			if !ok {
				t.Fatal("closed before completion")
			}
			if event.Type == protocol.EventMessageDelta {
				reply.WriteString(event.Text)
			}
			if event.Type == protocol.EventSessionEnd {
				if event.Outcome != "succeeded" || reply.String() != secret {
					logs, _ := c.TransportPlugins(ctx, protocol.TransportPluginsRequest{Action: "logs", SessionID: session.SessionID})
					t.Fatalf("local model round trip failed: reply=%q; event=%+v logs=%+v", reply.String(), event, logs.Logs)
				}
				settled = true
			}
			if event.Type == protocol.EventSessionTitleChanged {
				if !settled {
					t.Fatal("generated title arrived before the chat settled")
				}
				for range 2 { // The chat and its separate title request both use privacy masking.
					select {
					case body := <-requests:
						if strings.Contains(body, secret) {
							t.Fatal("original reached HTTP provider")
						}
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
				}
				logs, err := c.TransportPlugins(ctx, protocol.TransportPluginsRequest{Action: "logs", SessionID: session.SessionID})
				if err != nil {
					t.Fatal(err)
				}
				if len(logs.Logs) != 2 {
					t.Fatalf("bad call log: count=%d", len(logs.Logs))
				}
				for _, log := range logs.Logs {
					if log.Status != "success" || strings.Contains(log.Data, secret) {
						t.Fatal("expected a successful, sanitized call log")
					}
				}
				diag, err := c.TelemetryDiagnostics(ctx, protocol.TelemetryDiagnosticsRequest{Limit: 10})
				if err != nil {
					t.Fatalf("TelemetryDiagnostics failed: %v", err)
				}
				if diag.TraceCount < 1 {
					t.Fatalf("expected at least 1 telemetry trace, got %+v", diag)
				}
				if !strings.Contains(diag.RenderedTraces, "sable.session.prompt") || !strings.Contains(diag.RenderedTraces, "pi.ai.request") {
					t.Fatalf("expected prompt and pi.ai.request spans in rendered traces:\n%s", diag.RenderedTraces)
				}
				if diag.RequestDuration == nil || diag.RequestDuration.Count < 1 || diag.FirstChunkDuration == nil || diag.FirstChunkDuration.Count < 1 {
					t.Fatalf("expected request & TTFT duration metrics, got %+v", diag)
				}
				if strings.Contains(diag.RenderedTraces, secret) {
					t.Fatalf("telemetry trace leaked secret:\n%s", diag.RenderedTraces)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
