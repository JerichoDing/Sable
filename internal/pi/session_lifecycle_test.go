package pi

import (
	"context"
	"slices"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

func TestSessionArchiveAndRunIdentityRoundTrip(t *testing.T) {
	// Compiled sidecar + actual WebSocket contract, entirely isolated from user
	// configuration and paid providers.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PI_SIDECAR_SESSION_MODE", "echo")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, err := Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, capability := range []string{"session-archive", "session-runs"} {
		if !slices.Contains(c.HelloInfo().Capabilities, capability) {
			t.Fatalf("missing %s", capability)
		}
	}
	project := t.TempDir()
	created, err := c.CreateSession(ctx, protocol.SessionRequest{ProjectRoot: project, SessionID: "roundtrip", ReuseLive: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetSessionArchived(ctx, protocol.SetSessionArchivedRequest{ProjectRoot: project, SessionID: created.SessionID, Archived: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateSession(ctx, protocol.SessionRequest{ProjectRoot: project, SessionID: created.SessionID, ReuseLive: true}); err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(ctx, protocol.PromptRequest{SessionID: created.SessionID, RunID: "run-one", Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case event, ok := <-c.Events():
			if !ok {
				t.Fatal("closed before terminal event")
			}
			if event.RunID != "run-one" || event.Replay {
				t.Fatalf("wrong identity: %+v", event)
			}
			if event.Type != protocol.EventSessionEnd {
				continue
			}
			if event.Outcome != "succeeded" {
				t.Fatalf("terminal: %+v", event)
			}
			if err := c.Prompt(ctx, protocol.PromptRequest{SessionID: created.SessionID, RunID: "run-one", Text: "duplicate"}); err == nil {
				t.Fatal("duplicate accepted run ID was executed again")
			}
			return
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
