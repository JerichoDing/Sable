package browser

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"sable/internal/pi"
	"sable/internal/protocol"
)

func TestNativeTakeoverCancelsAgentAndKeepsOtherSessionsIndependent(t *testing.T) {
	s, _ := newTestService(t, nil)
	scope := pi.NativeScope{SessionID: "control-a", ProjectRoot: t.TempDir()}
	r, err := s.NewUserTab(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	id := r.Tab.ID
	if _, err = browserCall(s, scope, "preview_open", Operation{HTML: `<input aria-label="name"><button>Press</button>`}); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() {
		_, err := browserCall(s, scope, "wait_for", Operation{Selector: "#never-exists"})
		finished <- err
	}()
	deadline := time.After(5 * time.Second)
	for !s.Control(id).AgentRunning {
		select {
		case <-deadline:
			t.Fatal("agent operation did not start")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.SetUserControl(id, true); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("agent not canceled: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("takeover did not cancel pending work")
	}
	if state := s.Control(id); !state.UserControl || state.AgentRunning {
		t.Fatalf("incorrect control state: %+v", state)
	}
	if _, err := browserCall(s, scope, "new_tab", Operation{}); err == nil || !strings.Contains(err.Error(), "user control") {
		t.Fatalf("agent created tab during takeover: %v", err)
	}
	if _, err := s.UserOperation(ctx, id, "reload", protocol.BrowserOperation{}); err != nil {
		t.Fatal(err)
	}
	other := pi.NativeScope{SessionID: "control-b", ProjectRoot: t.TempDir()}
	if _, err := browserCall(s, other, "new_tab", Operation{}); err != nil {
		t.Fatalf("takeover blocked other conversation: %v", err)
	}
	if _, err := s.NewUserTab(ctx, scope); err != nil {
		t.Fatalf("native new tab blocked: %v", err)
	}
	if err := s.SetUserControl(id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := browserCall(s, scope, "observe", Operation{TabID: id}); err != nil {
		t.Fatalf("return control failed: %v", err)
	}
}

func TestCancelSessionInterruptsInFlightAndStopsTabs(t *testing.T) {
	s, eng := newTestService(t, nil)
	scope := pi.NativeScope{SessionID: "bg-auto", ProjectRoot: t.TempDir(), TriggeredBy: "automation"}
	created, err := browserCall(s, scope, "new_tab", Operation{URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if s.SessionExecutionSource(scope.SessionID) != SourceAutomation {
		t.Fatalf("execution source = %q, want automation", s.SessionExecutionSource(scope.SessionID))
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := browserCall(s, scope, "wait_for", Operation{TabID: created.Tab.ID, Selector: "#never-exists"})
		errCh <- err
	}()
	deadline := time.After(3 * time.Second)
	for !s.IsSessionRunning(scope.SessionID) {
		select {
		case <-deadline:
			t.Fatal("session never became running")
		default:
			time.Sleep(time.Millisecond)
		}
	}

	s.CancelSession(scope.SessionID)

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("CancelSession did not interrupt in-flight wait")
	}

	// Verify StopLoading was invoked on the tab.
	tab := eng.tabs[0]
	if tab.stopCalls.Load() == 0 {
		t.Fatal("CancelSession did not call StopLoading on active tab")
	}
}
