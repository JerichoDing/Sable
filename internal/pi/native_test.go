package pi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"sable/internal/protocol"
)

func nativeSocketFixture(t *testing.T) (*transport, *websocket.Conn) {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		accepted <- ws
	}))
	t.Cleanup(server.Close)
	u, _ := url.Parse(server.URL)
	port, _ := strconv.Atoi(u.Port())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tr, err := dialTransport(ctx, port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.close() })
	var ws *websocket.Conn
	select {
	case ws = <-accepted:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	t.Cleanup(func() { _ = ws.Close() })
	return tr, ws
}
func readNative(t *testing.T, ws *websocket.Conn) protocol.NativeResponse {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var res protocol.NativeResponse
	if err := ws.ReadJSON(&res); err != nil {
		t.Fatal(err)
	}
	return res
}
func writeNative(t *testing.T, ws *websocket.Conn, id int, run, root, capability string) {
	t.Helper()
	if err := ws.WriteJSON(protocol.NativeRequest{JSONRPC: "2.0", ID: fmt.Sprintf("native:%d", id), Method: "native.call", Params: protocol.NativeCall{SessionID: "s", RunID: run, ProjectRoot: root, Capability: capability, Action: "observe", TimeoutMS: 10000}}); err != nil {
		t.Fatal(err)
	}
}

func TestNativePendingCallDoesNotBlockForwardRPCOrEventsAndCancellation(t *testing.T) {
	tr, ws := nativeSocketFixture(t)
	project := t.TempDir()
	tr.registerNativeSession(protocol.SessionRequest{ProjectRoot: project, AttachedDirs: []string{"/attached"}}, "s")
	req := protocol.PromptRequest{SessionID: "s", RunID: "run"}
	if err := tr.beginNativeRun(&req); err != nil {
		t.Fatal(err)
	}
	entered := make(chan NativeScope, 1)
	stopped := make(chan struct{})
	tr.configureNative([]string{"browser"}, func(ctx context.Context, scope NativeScope, _ protocol.NativeCall) (any, error) {
		entered <- scope
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	})
	writeNative(t, ws, 1, "run", project, "browser")
	select {
	case scope := <-entered:
		if scope.SessionID != "s" || scope.AttachedDirs[0] != "/attached" {
			t.Fatal("scope not host-bound")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("handler not started")
	}
	if err := ws.WriteJSON(protocol.Notification{JSONRPC: "2.0", Method: "event", Params: protocol.Event{Type: protocol.EventMessageDelta, SessionID: "s", RunID: "run", Text: "stream continues"}}); err != nil {
		t.Fatal(err)
	}
	forward := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		forward <- tr.call(ctx, "probe", nil, nil)
	}()
	var f protocol.Request
	if err := ws.ReadJSON(&f); err != nil {
		t.Fatal(err)
	}
	if err := ws.WriteJSON(protocol.Response{JSONRPC: "2.0", ID: f.ID, Result: map[string]bool{"ok": true}}); err != nil {
		t.Fatal(err)
	}
	if err := <-forward; err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-tr.events:
		if e.Text != "stream continues" {
			t.Fatal("lost streaming event")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("native handler blocked stream")
	}
	if err := ws.WriteJSON(map[string]any{"jsonrpc": "2.0", "method": "native.cancel", "params": protocol.NativeCancel{ID: "native:1"}}); err != nil {
		t.Fatal(err)
	}
	res := readNative(t, ws)
	if res.ID != "native:1" || res.Error == nil || res.Error.Code != -32800 {
		t.Fatalf("cancel response=%+v", res)
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("backend context not cancelled")
	}
}

func TestNativeRejectsUnavailableWrongScopePlanModeAndStaleCalls(t *testing.T) {
	tr, ws := nativeSocketFixture(t)
	project := t.TempDir()
	var effects atomic.Int32
	tr.registerNativeSession(protocol.SessionRequest{ProjectRoot: project}, "s")
	req := protocol.PromptRequest{SessionID: "s", RunID: "run"}
	_ = tr.beginNativeRun(&req)
	writeNative(t, ws, 1, "run", project, "browser")
	if readNative(t, ws).Error == nil {
		t.Fatal("default native access is enabled")
	}
	tr.configureNative([]string{"browser"}, func(context.Context, NativeScope, protocol.NativeCall) (any, error) {
		effects.Add(1)
		return map[string]bool{"ok": true}, nil
	})
	for i, call := range []struct{ run, root, cap string }{{"old", project, "browser"}, {"run", project + "-other", "browser"}, {"run", project, "computer"}} {
		writeNative(t, ws, i+2, call.run, call.root, call.cap)
		if readNative(t, ws).Error == nil {
			t.Fatal("invalid scope executed")
		}
	}
	writeNative(t, ws, 5, "run", project, "browser")
	if res := readNative(t, ws); res.Error != nil {
		t.Fatal(res.Error)
	}
	writeNative(t, ws, 5, "run", project, "browser")
	if readNative(t, ws).Error == nil {
		t.Fatal("replayed operation executed")
	}
	_ = ws.WriteJSON(protocol.Notification{JSONRPC: "2.0", Method: "event", Params: protocol.Event{Type: protocol.EventSessionEnd, SessionID: "s", RunID: "run"}})
	writeNative(t, ws, 6, "run", project, "browser")
	if readNative(t, ws).Error == nil {
		t.Fatal("terminal run retained native authority")
	}
	if effects.Load() != 1 {
		t.Fatal("rejected calls caused side effects")
	}
	tr.forgetNativeSession("s")
	tr.registerNativeSession(protocol.SessionRequest{ProjectRoot: project, ReadOnly: true}, "s")
	_ = tr.beginNativeRun(&req)
	writeNative(t, ws, 7, "run", project, "browser")
	if readNative(t, ws).Error == nil {
		t.Fatal("plan mode gained native authority")
	}
}

func TestNativeTimeoutRevocationAndDisconnectCancelBackend(t *testing.T) {
	for _, reason := range []string{"timeout", "revoke", "disconnect", "terminal"} {
		t.Run(reason, func(t *testing.T) {
			tr, ws := nativeSocketFixture(t)
			project := t.TempDir()
			tr.registerNativeSession(protocol.SessionRequest{ProjectRoot: project}, "s")
			req := protocol.PromptRequest{SessionID: "s", RunID: "run"}
			_ = tr.beginNativeRun(&req)
			entered, stopped := make(chan struct{}), make(chan error, 1)
			tr.configureNative([]string{"computer"}, func(ctx context.Context, _ NativeScope, _ protocol.NativeCall) (any, error) {
				close(entered)
				<-ctx.Done()
				stopped <- ctx.Err()
				return nil, ctx.Err()
			})
			timeout := 10000
			if reason == "timeout" {
				timeout = 30
			}
			_ = ws.WriteJSON(protocol.NativeRequest{JSONRPC: "2.0", ID: "native:1", Method: "native.call", Params: protocol.NativeCall{SessionID: "s", RunID: "run", ProjectRoot: project, Capability: "computer", Action: "observe", TimeoutMS: timeout}})
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("handler not started")
			}
			switch reason {
			case "revoke":
				tr.configureNative(nil, nil)
			case "disconnect":
				_ = ws.Close()
			case "terminal":
				tr.endNativeRun("s", "run")
			}
			select {
			case err := <-stopped:
				if reason == "timeout" && err != context.DeadlineExceeded {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("backend outlived its authority")
			}
			if reason != "disconnect" {
				if readNative(t, ws).Error == nil {
					t.Fatal("cancelled operation reported success")
				}
			}
		})
	}
}

func TestNativeNumericResponsesRemainSeparate(t *testing.T) {
	tr, ws := nativeSocketFixture(t)
	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		done <- tr.call(ctx, "probe", nil, nil)
	}()
	var forward protocol.Request
	_ = ws.ReadJSON(&forward)
	_ = ws.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": strconv.FormatInt(forward.ID, 10), "result": true})
	_ = ws.WriteJSON(protocol.Response{JSONRPC: "2.0", ID: forward.ID, Result: json.RawMessage(`{"valid":true}`)})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// The abort RPC must precede the native cancellation response on the wire.
// Otherwise the sidecar can settle the still-active run as failed. Conversely,
// local cancellation must not wait for the abort reply: SDK abort may await it.
func TestAbortWritesBeforeNativeCancellationWithoutWaitingForReply(t *testing.T) {
	tr, ws := nativeSocketFixture(t)
	project := t.TempDir()
	tr.registerNativeSession(protocol.SessionRequest{ProjectRoot: project}, "s")
	req := protocol.PromptRequest{SessionID: "s", RunID: "run"}
	if err := tr.beginNativeRun(&req); err != nil {
		t.Fatal(err)
	}
	entered, stopped := make(chan struct{}), make(chan struct{})
	tr.configureNative([]string{"browser"}, func(ctx context.Context, _ NativeScope, _ protocol.NativeCall) (any, error) {
		close(entered)
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	})
	writeNative(t, ws, 1, "run", project, "browser")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("native handler did not start")
	}
	done := make(chan error, 1)
	go func() {
		done <- (&client{transport: tr}).Abort(ctx, protocol.AbortRequest{SessionID: "s", RunID: "run"})
	}()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var abort protocol.Request
	if err := ws.ReadJSON(&abort); err != nil {
		t.Fatalf("first frame must be abort RPC, not native response: %v", err)
	}
	if abort.Method != "abort" {
		t.Fatalf("first frame=%+v, want abort", abort)
	}
	res := readNative(t, ws)
	if res.ID != "native:1" || res.Error == nil || res.Error.Code != -32800 {
		t.Fatalf("native cancellation response=%+v", res)
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("backend cancellation waited for abort reply")
	}
	if err := ws.WriteJSON(protocol.Response{JSONRPC: "2.0", ID: abort.ID, Result: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestNativeBridgeV2CapabilitiesReadOnlyScopeAndTimeouts(t *testing.T) {
	tr, ws := nativeSocketFixture(t)
	project := t.TempDir()
	reqScope := &protocol.SessionScope{TeamID: "team-1", BotID: "bot-1", ContextID: "ctx-1"}
	tr.registerNativeSession(protocol.SessionRequest{
		ProjectRoot: project,
		ReadOnly:    true,
		TriggeredBy: "automation",
		Scope:       reqScope,
	}, "s-ro")
	// Mutating caller's scope after registration must not affect stored NativeScope.
	reqScope.TeamID = "mutated"
	promptReq := protocol.PromptRequest{SessionID: "s-ro", RunID: "run-ro"}
	if err := tr.beginNativeRun(&promptReq); err != nil {
		t.Fatal(err)
	}
	var gotScope NativeScope
	tr.configureNative([]string{"planning", "browser", "vault", "collab", "automation", "computer", "team"}, func(_ context.Context, scope NativeScope, call protocol.NativeCall) (any, error) {
		gotScope = scope
		return map[string]string{"action": call.Action}, nil
	})
	// Allowed read-only planning query succeeds and carries TriggeredBy + deep-copied Scope.
	_ = ws.WriteJSON(protocol.NativeRequest{
		JSONRPC: "2.0", ID: "native:1", Method: "native.call",
		Params: protocol.NativeCall{SessionID: "s-ro", RunID: "run-ro", ProjectRoot: project, Capability: "planning", Action: "list_todos", TimeoutMS: 5000},
	})
	if res := readNative(t, ws); res.Error != nil {
		t.Fatalf("allowlisted read-only planning call rejected: %+v", res.Error)
	}
	if gotScope.TriggeredBy != "automation" || gotScope.Scope == nil || gotScope.Scope.TeamID != "team-1" {
		t.Fatalf("unexpected NativeScope: %+v", gotScope)
	}
	// Mutating planning call in plan mode is rejected fail-closed.
	_ = ws.WriteJSON(protocol.NativeRequest{
		JSONRPC: "2.0", ID: "native:2", Method: "native.call",
		Params: protocol.NativeCall{SessionID: "s-ro", RunID: "run-ro", ProjectRoot: project, Capability: "planning", Action: "create_todo", TimeoutMS: 5000},
	})
	if res := readNative(t, ws); res.Error == nil {
		t.Fatal("mutating planning call allowed in plan mode")
	}
	// Browser remains blocked in plan mode.
	_ = ws.WriteJSON(protocol.NativeRequest{
		JSONRPC: "2.0", ID: "native:3", Method: "native.call",
		Params: protocol.NativeCall{SessionID: "s-ro", RunID: "run-ro", ProjectRoot: project, Capability: "browser", Action: "observe", TimeoutMS: 5000},
	})
	if res := readNative(t, ws); res.Error == nil {
		t.Fatal("browser call allowed in plan mode")
	}
	// Collab wait allows long timeout up to 7,230,000ms; non-collab rejects >120,000ms.
	tr.registerNativeSession(protocol.SessionRequest{ProjectRoot: project, TriggeredBy: "user"}, "s-rw")
	rwPrompt := protocol.PromptRequest{SessionID: "s-rw", RunID: "run-rw"}
	if err := tr.beginNativeRun(&rwPrompt); err != nil {
		t.Fatal(err)
	}
	_ = ws.WriteJSON(protocol.NativeRequest{
		JSONRPC: "2.0", ID: "native:4", Method: "native.call",
		Params: protocol.NativeCall{SessionID: "s-rw", RunID: "run-rw", ProjectRoot: project, Capability: "collab", Action: "wait", TimeoutMS: 7_200_000},
	})
	if res := readNative(t, ws); res.Error != nil {
		t.Fatalf("collab.wait long timeout rejected: %+v", res.Error)
	}
	_ = ws.WriteJSON(protocol.NativeRequest{
		JSONRPC: "2.0", ID: "native:5", Method: "native.call",
		Params: protocol.NativeCall{SessionID: "s-rw", RunID: "run-rw", ProjectRoot: project, Capability: "browser", Action: "observe", TimeoutMS: 300_000},
	})
	if res := readNative(t, ws); res.Error == nil {
		t.Fatal("browser call exceeded 120s cap without error")
	}
}
