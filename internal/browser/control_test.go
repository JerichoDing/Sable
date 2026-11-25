package browser

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
)

func TestNativeTakeoverCancelsAgentAndKeepsOtherSessionsIndependent(t *testing.T) {
	s := New(true, nil)
	defer s.Close()
	scope := pi.NativeScope{SessionID: "control-a", ProjectRoot: t.TempDir()}
	r, err := s.NewUserTab(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	id := r.Tab.ID
	if _, err = browserCall(s, scope, "preview", protocol.BrowserOperation{HTML: `<input aria-label="name"><button onclick="this.textContent='clicked'">Press</button>`}); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() {
		_, err := browserCall(s, scope, "wait", protocol.BrowserOperation{Selector: "#never-exists"})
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
	if _, err := browserCall(s, scope, "new", protocol.BrowserOperation{}); err == nil || !strings.Contains(err.Error(), "user control") {
		t.Fatalf("agent created tab during takeover: %v", err)
	}
	if _, err := s.UserOperation(ctx, id, "reload", protocol.BrowserOperation{}); err != nil {
		t.Fatal(err)
	}
	other := pi.NativeScope{SessionID: "control-b", ProjectRoot: t.TempDir()}
	if _, err := browserCall(s, other, "new", protocol.BrowserOperation{}); err != nil {
		t.Fatalf("takeover blocked other conversation: %v", err)
	}
	if _, err := s.NewUserTab(ctx, scope); err != nil {
		t.Fatalf("native new tab blocked: %v", err)
	}
	if err := s.SetUserControl(id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := browserCall(s, scope, "observe", protocol.BrowserOperation{TabID: id}); err != nil {
		t.Fatalf("return control failed: %v", err)
	}
}
