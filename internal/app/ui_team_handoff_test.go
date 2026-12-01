package app

import (
	"context"
	"encoding/json"
	"sable/internal/chat"
	"sable/internal/protocol"
	"sable/internal/team"
	"testing"
)

func TestTeamHandoffUIReasonDraftCancelAndReload(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupConversationTestApp(t)
		ctx := context.Background()
		s, _ := a.teamRuntime.Repository(ctx)
		u := &a.teamUI
		binding, err := s.GroupContext(ctx, u.teamID, u.actor, "messages", u.actor)
		if err != nil {
			t.Fatal(err)
		}
		r, _, err := s.AcceptRun(ctx, team.RunRequest{Team: u.teamID, Actor: u.actor, Context: binding.ID, ID: "source", Request: "source", Payload: json.RawMessage(`{"text":"delegate"}`)})
		if err != nil {
			t.Fatal(err)
		}
		if err = s.RecordEvent(ctx, team.RunEvent{Team: u.teamID, Run: r.ID, Generation: r.Generation, Sequence: 1, State: "running"}); err != nil {
			t.Fatal(err)
		}
		work, err := s.SendHandoff(ctx, u.teamID, u.actor, r.ID, protocol.GroupHandoffCommand{RequestID: "ui", Target: "Research", Message: "Check sources"})
		if err != nil {
			t.Fatal(err)
		}
		tt := foundationTester(a, 880, 580, a.teamView)
		tt.SetDark(dark)
		tt.Frame()
		selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
		scheduleClick(t, tt, "group-handoffs")
		scheduleClick(t, tt, "handoff-cancel-"+work.ID)
		scheduleClick(t, tt, "handoff-cancel-confirm")
		if u.handoffs[0].State != "open" {
			t.Fatal("cancelled without reason")
		}
		scheduleClick(t, tt, "编辑取消交接理由")
		tt.Type("User stopped waiting")
		scheduleClick(t, tt, "group-handoffs")
		scheduleClick(t, tt, "group-handoffs")
		if a.groupComposer().handoffReason != "User stopped waiting" {
			t.Fatal("lost draft")
		}
		var pending []func()
		u.work = func(fn func()) { pending = append(pending, fn) }
		scheduleClick(t, tt, "确认取消交接")
		scheduleClick(t, tt, "确认取消交接")
		if len(pending) != 1 {
			t.Fatal("duplicate cancel")
		}
		pending[0]()
		tt.Frame()
		if u.err != "" || u.handoffs[0].State != "cancelled" || u.handoffs[0].Reason != "User stopped waiting" {
			t.Fatal(u.err, u.handoffs)
		}
		u.work = func(fn func()) { fn() }
		scheduleClick(t, tt, "group-refresh")
		if len(u.handoffs) != 1 || u.handoffs[0].State != "cancelled" {
			t.Fatal("lost persisted handoff")
		}
	}
}

func TestTeamHandoffActionsFitNarrowPanel(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupConversationTestApp(t)
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		u := &a.teamUI
		u.groupOpen = "messages"
		u.handoffs = []team.Handoff{{Team: u.teamID, ID: "narrow", From: u.actor, Target: u.actor, State: "open", Run: "task", ReturnRun: "return", Message: "测试交接"}}
		tt := foundationTester(a, 320, 800, a.teamHandoffPanel)
		tt.SetDark(dark)
		tt.Frame()
		keys := []string{"handoff-result-narrow", "handoff-source-narrow", "handoff-cancel-narrow"}
		for i, key := range keys {
			r := foundationRect(t, tt, key)
			foundationInside(t, r, 320, 800)
			for _, prior := range keys[:i] {
				foundationSeparate(t, r, foundationRect(t, tt, prior))
			}
		}
		scheduleClick(t, tt, "handoff-cancel-narrow")
		if a.groupComposer().handoffCancelID != "narrow" {
			t.Fatal("wrapped cancellation action was not clickable")
		}
	}
}
