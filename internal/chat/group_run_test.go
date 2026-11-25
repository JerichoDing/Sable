package chat

import (
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/team"
	"testing"
)

func TestGroupRunTrackedBeforeReplayAndBackgroundPermission(t *testing.T) {
	h := managerFixture(t)
	h.manager.useClient(h.client, nil)
	b := team.Context{Team: "team", ID: "group-context", Bot: "bot", Kind: "group", SessionID: "group-session", ProjectRoot: t.TempDir(), Name: "Bot"}
	r := team.Run{Team: b.Team, Context: b.ID, ID: "delivery", State: "accepted"}
	if err := h.manager.TrackGroupRun(b, r, nil); err != nil {
		t.Fatal(err)
	}
	ch := h.manager.views[b.SessionID]
	h.client.events <- protocol.Event{Type: protocol.EventMessageEnd, SessionID: b.SessionID, Replay: true, Role: "user", Text: "older request"}
	count := 1
	if err := h.manager.TrackGroupRun(b, r, &protocol.SessionResponse{SessionID: b.SessionID, ReplayEvents: &count}); err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	h.client.events <- protocol.Event{Type: protocol.EventMessageEnd, SessionID: b.SessionID, RunID: r.ID, Role: "user", Text: "group task"}
	h.client.events <- protocol.Event{Type: protocol.EventMessageStart, SessionID: b.SessionID, RunID: r.ID, Role: "assistant"}
	h.client.events <- protocol.Event{Type: protocol.EventMessageDelta, SessionID: b.SessionID, RunID: r.ID, Text: "background result"}
	h.client.events <- protocol.Event{Type: protocol.EventPermissionRequest, SessionID: b.SessionID, RunID: r.ID, RequestID: "permission", ToolName: "write"}
	h.until(t, func() bool { return ch.perm != nil })
	if ch.perm.id != "permission" || ch.streamingReply().text != "background result" || len(ch.messages) != 3 {
		t.Fatal("background group event lost")
	}
	got, err := h.manager.OpenTeam(b, b.Bot, r)
	if err != nil || got != ch || got.perm == nil {
		t.Fatal("opening group lost permission", err)
	}
	h.client.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: b.SessionID, RunID: r.ID, Outcome: "succeeded"}
	h.until(t, func() bool { return !ch.runActive })
	// Another queued task reuses the same view and preserves history/draft.
	ch.input = "keep"
	r.ID = "next"
	if err := h.manager.TrackGroupRun(b, r, nil); err != nil {
		t.Fatal(err)
	}
	if ch.input != "keep" || len(ch.messages) != 3 || !ch.ignoreReplay {
		t.Fatal("next delivery replaced model")
	}
	r.State = "failed"
	if err := h.manager.TrackGroupRun(b, r, nil); err != nil {
		t.Fatal(err)
	}
	if ch.preparing || ch.runActive || !ch.ready.closed {
		t.Fatal("create failure left group blocked")
	}
	before := len(ch.messages)
	ch.input = "must use the durable group outbox"
	if ch.canSend() {
		t.Fatal("group detail bypasses outbox")
	}
	ch.SendPrompt(ch.input)
	if len(ch.messages) != before {
		t.Fatal("group detail accepted a direct prompt")
	}
	// Trusted Main can inspect the same cached model after membership removal.
	// Public Host history/stop APIs will authorize that actor again.
	got, err = h.manager.OpenTeam(b, "main", r)
	if err != nil || got != ch || got.team.actor != "main" {
		t.Fatal("Main cannot inspect group history", err)
	}
}

func TestAutomationRunTrackedAndCannotBypassTaskQueue(t *testing.T) {
	h := managerFixture(t)
	h.manager.useClient(h.client, nil)
	b := team.Context{Team: "team", ID: "task-context", Bot: "bot", Kind: "direct", AutomationTask: "task", SessionID: "task-session", ProjectRoot: t.TempDir()}
	r := team.Run{Team: b.Team, Context: b.ID, ID: "occurrence", State: "accepted"}
	if err := h.manager.TrackQueuedRun(b, r, nil); err != nil {
		t.Fatal(err)
	}
	ch := h.manager.views[b.SessionID]
	zero := 0
	if err := h.manager.TrackQueuedRun(b, r, &protocol.SessionResponse{SessionID: b.SessionID, ReplayEvents: &zero}); err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	h.client.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: b.SessionID, RunID: r.ID, Outcome: "succeeded"}
	h.until(t, func() bool { return !ch.runActive })
	ch.input = "bypass scheduled grant"
	before := len(ch.messages)
	if ch.canSend() {
		t.Fatal("automation history became interactive")
	}
	ch.SendPrompt(ch.input)
	if len(ch.messages) != before {
		t.Fatal("queued automation bypassed")
	}
	r.State = "succeeded"
	if got, err := h.manager.OpenTeam(b, "main", r); err != nil || got != ch {
		t.Fatal("Main cannot inspect automation", err)
	}
}
