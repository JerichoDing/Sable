package team

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
)

func TestSideQuestionRealSDKZeroToolsAndUnchangedSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")
	s, _ := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, _ := s.Bot(ctx, "t", "worker")
	output := filepath.Join(b.ProjectRoot, "side-question-must-not-write.txt")
	var calls, sideCalls atomic.Int32
	entered := make(chan struct{})
	primaryEntered := make(chan struct{})
	primaryStopped := make(chan struct{})
	activeSideEntered := make(chan struct{})
	localModel(t, s, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		messages := string(body["messages"])
		isSide := strings.Contains(messages, "Conversation evidence:")
		if isSide {
			sideCalls.Add(1)
			var tools []any
			if len(body["tools"]) > 0 {
				_ = json.Unmarshal(body["tools"], &tools)
			}
			if len(tools) != 0 {
				t.Error("side request exposed tools", string(body["tools"]))
			}
			if !strings.Contains(messages, "SOURCE_PROGRESS") {
				t.Error("missing source snapshot")
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if !isSide && strings.Contains(messages, "PRIMARY_HOLD") {
			fmt.Fprint(w, "data: {\"id\":\"hold\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"SOURCE_PROGRESS still running\"},\"finish_reason\":null}]}\n\n")
			w.(http.Flusher).Flush()
			close(primaryEntered)
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			close(primaryStopped)
			return
		}
		if isSide && strings.Contains(messages, "SIDE_ACTIVE_CANCEL") {
			w.(http.Flusher).Flush()
			close(activeSideEntered)
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		if isSide && strings.Contains(messages, "SIDE_CANCEL") {
			w.(http.Flusher).Flush()
			close(entered)
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		delta := map[string]any{"content": "SOURCE_PROGRESS"}
		finish := "stop"
		if isSide {
			delta = map[string]any{"content": "Snapshot answer"}
		}
		if isSide && strings.Contains(messages, "SIDE_TOOL") {
			args, _ := json.Marshal(map[string]string{"path": output, "content": "must never execute"})
			delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "forbidden", "type": "function", "function": map[string]any{"name": "write", "arguments": string(args)}}}}
			finish = "tool_calls"
		}
		data, _ := json.Marshal(map[string]any{"id": "side-fixture", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", data)
	})
	c, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h := NewHost(s, c)
	defer h.Disconnect()
	if _, err := h.Submit(ctx, "t", "worker", "c", "primary", "primary", Prompt{Text: "Describe progress"}); err != nil {
		t.Fatal(err)
	}
	for finished := false; !finished; {
		select {
		case event := <-c.Events():
			if err := h.HandleEvent(event); err != nil {
				t.Fatal(err)
			}
			if event.Type == protocol.EventSessionEnd && event.RunID == "primary" {
				if event.Outcome != "succeeded" {
					t.Fatal(event)
				}
				finished = true
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	before, err := h.ReadHistory(ctx, "t", "worker", "c", "", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	ask := func(id, question string) protocol.SideQuestionResponse {
		t.Helper()
		result, err := h.askSideQuestion(ctx, "t", "worker", "c", id, question, nil)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	usagePage, err := s.RunUsagePage(ctx, "t", "worker", "c", 0, 10)
	if err != nil || len(usagePage) != 1 || usagePage[0].Execution == nil || usagePage[0].Execution.Capabilities == nil {
		t.Fatal("missing real SDK execution metadata", usagePage, err)
	}
	unknownUsage := 0
	for _, m := range usagePage[0].Execution.Messages {
		if m.Usage != nil {
			unknownUsage++
			if m.Usage.Status != "unknown" || m.Usage.TotalTokens != 0 {
				t.Fatal("unreported SDK usage called known", m.Usage)
			}
		}
	}
	if unknownUsage != 1 {
		t.Fatal("missing assistant usage", unknownUsage)
	}
	first := ask("success", "SIDE_SUCCESS")
	if len(first.Attempts) != 1 || first.Attempts[0].Status != "unknown" {
		t.Fatal("side usage defaults called known", first.Attempts)
	}
	if first.State != "done" || first.Answer != "Snapshot answer" || first.Snapshot == nil || !first.Snapshot.Live {
		t.Fatal(first)
	}
	if retry := ask("success", "SIDE_SUCCESS"); !reflect.DeepEqual(retry, first) || sideCalls.Load() != 1 {
		t.Fatal("replayed side question", retry, sideCalls.Load())
	}
	failed := ask("tool", "SIDE_TOOL")
	if failed.State != "failed" || failed.Answer != "" || len(failed.Attempts) != 2 {
		t.Fatal("tool response accepted", failed)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("side tool executed", err)
	}
	binding, err := s.ContextBinding(ctx, "t", "worker", "c")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CancelSideQuestion(ctx, protocol.CancelSideQuestionRequest{ProjectRoot: binding.ProjectRoot, Scope: binding.scope(), SessionID: binding.SessionID, QuestionID: "early"}); err != nil {
		t.Fatal(err)
	}
	if result := ask("early", "SIDE_EARLY"); result.State != "cancelled" || sideCalls.Load() != 3 {
		t.Fatal(result)
	}
	questionCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := h.askSideQuestion(questionCtx, "t", "worker", "c", "cancel", "SIDE_CANCEL", nil)
		done <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	stop()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancel lost")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// Same question returns its cancellation, not a new request.
	if result := ask("cancel", "SIDE_CANCEL"); result.State != "cancelled" {
		t.Fatal(result)
	}
	if err := c.CloseSession(ctx, protocol.CloseSessionRequest{SessionID: binding.SessionID}); err != nil {
		t.Fatal(err)
	}
	persisted := ask("persisted", "SIDE_PERSISTED")
	if persisted.State != "done" || persisted.Snapshot == nil || persisted.Snapshot.Live {
		t.Fatal(persisted)
	}
	after, err := h.ReadHistory(ctx, "t", "worker", "c", "", 0, 100)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("side questions modified SDK history", err)
	}
	var runs int
	if err := s.db.QueryRow("SELECT count(*) FROM runs").Scan(&runs); err != nil || runs != 1 {
		t.Fatal(runs, err)
	}
	if calls.Load() != 6 || sideCalls.Load() != 5 {
		t.Fatal("unexpected calls", calls.Load(), sideCalls.Load())
	}
	if _, err := h.Submit(ctx, "t", "worker", "c", "primary-live", "primary-live", Prompt{Text: "PRIMARY_HOLD"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-primaryEntered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	liveCtx, cancelLiveSide := context.WithCancel(ctx)
	liveDone := make(chan error, 1)
	go func() {
		_, err := h.askSideQuestion(liveCtx, "t", "worker", "c", "side-active", "SIDE_ACTIVE_CANCEL", nil)
		liveDone <- err
	}()
	select {
	case <-activeSideEntered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancelLiveSide()
	select {
	case err := <-liveDone:
		if err == nil {
			t.Fatal("active side cancellation lost")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case <-primaryStopped:
		t.Fatal("side cancellation stopped primary HTTP request")
	default:
	}
	if main, err := s.Run(ctx, "t", "primary-live"); err != nil || main.State != "running" {
		t.Fatal("side changed primary Run", main, err)
	}
	if err := h.Cancel(ctx, "t", "worker", "primary-live"); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case event := <-c.Events():
			if err := h.HandleEvent(event); err != nil {
				t.Fatal(err)
			}
			if event.Type == protocol.EventSessionEnd && event.RunID == "primary-live" {
				if event.Outcome != "cancelled" {
					t.Fatal(event)
				}
				if calls.Load() != 8 || sideCalls.Load() != 6 {
					t.Fatal(calls.Load(), sideCalls.Load())
				}
				chat, err := s.CreateSideChat(ctx, "t", "worker", "c", "durable-chat")
				if err != nil {
					t.Fatal(err)
				}
				first, err := h.SendSideQuestion(ctx, "t", "worker", "c", chat.ID, "durable-one", "SIDE_DURABLE")
				if err != nil || first.State != "done" || first.Result == nil || first.Result.Snapshot == nil {
					t.Fatal(first, err)
				}
				duplicate, err := h.SendSideQuestion(ctx, "t", "worker", "c", chat.ID, "durable-one", "SIDE_DURABLE")
				if err != nil || !reflect.DeepEqual(first, duplicate) || calls.Load() != 9 {
					t.Fatal("durable duplicate replayed", duplicate, err, calls.Load())
				}
				if _, err := c.SideQuestion(ctx, protocol.SideQuestionRequest{ProjectRoot: binding.ProjectRoot, Scope: binding.scope(), SessionID: binding.SessionID, QuestionID: "durable-one", Question: "SIDE_DURABLE"}); err == nil || !strings.Contains(err.Error(), "already persisted") {
					t.Fatal("durable save did not release runtime result", err)
				}
				second, err := h.SendSideQuestion(ctx, "t", "worker", "c", chat.ID, "durable-two", "SIDE_FOLLOWUP")
				if err != nil || second.State != "done" || !reflect.DeepEqual(second.HistoryIDs, []string{"durable-one"}) || calls.Load() != 10 {
					t.Fatal("followup history", second, err, calls.Load())
				}
				if err := s.db.QueryRow("SELECT count(*) FROM runs").Scan(&runs); err != nil || runs != 2 {
					t.Fatal("side chat created main Run", runs, err)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
