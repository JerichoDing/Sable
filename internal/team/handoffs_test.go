package team

import (
	"context"
	"database/sql"
	"errors"
	"mygo-pilot/internal/protocol"
	"path/filepath"
	"testing"
)

func handoffFixture(t *testing.T) (*Store, *Host, *testRuntime, protocol.PromptRequest) {
	t.Helper()
	s, g := groupFixture(t)
	g.Members = append(g.Members, "other")
	if err := s.UpdateGroup(context.Background(), "main", g); err != nil {
		t.Fatal(err)
	}
	rt := &testRuntime{}
	h := NewHost(s, rt)
	t.Cleanup(func() { h.Disconnect() })
	post(t, s, "source", "delegate checks")
	if _, err := h.DrainDeliveries(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s, h, rt, rt.prompts[0]
}

func TestHandoffResultGrantAndNativeIdentity(t *testing.T) {
	s, h, rt, source := handoffFixture(t)
	ctx := context.Background()
	work := sendWork(t, s, "admin", source.RunID, "worker", "worker")
	handoffDrain(t, h)
	worker := promptFor(t, rt, work.Delivery)
	child := sendWork(t, s, "worker", worker.RunID, "peer", "other")
	handoffDrain(t, h)
	peer := promptFor(t, rt, child.Delivery)
	if _, err := h.HandleTeamCall(ctx, worker.SessionID, worker.RunID, "handoff", map[string]any{"action": "send", "sourceRun": source.RunID}); err == nil {
		t.Fatal("forged source accepted")
	}
	if err := h.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, RunID: peer.RunID, SessionID: peer.SessionID, Outcome: "succeeded", Messages: []protocol.RunMessageRef{{EntryID: "peer-answer", Role: "assistant"}}}); err != nil {
		t.Fatal(err)
	}
	handoffDrain(t, h)
	resultRT := &resultRuntime{read: func(q protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
		if q.Scope.BotID != "other" || q.RunID != peer.RunID {
			t.Fatal(q)
		}
		return protocol.ReadRunResultResponse{SessionID: q.SessionID, RunID: q.RunID, State: "succeeded", Total: 1, NextOffset: -1, Messages: []protocol.RunResultMessage{{EntryID: "peer-answer", Text: "scoped evidence"}}}, nil
	}}
	h.mu.Lock()
	h.runtime = resultRT
	h.mu.Unlock()
	result, err := h.ReadHandoffResult(ctx, "t", "worker", "group", child.ID, 0, 1)
	if err != nil || result.Result.Messages[0].Text != "scoped evidence" {
		t.Fatal(result, err)
	}
	if _, err := h.ReadHandoffResult(ctx, "t", "outsider", "group", child.ID, 0, 1); !errors.Is(err, ErrForbidden) {
		t.Fatal("outsider read", err)
	}
	if _, err := h.ReadHandoffResult(ctx, "t", "worker", "wrong-group", child.ID, 0, 1); !errors.Is(err, ErrForbidden) {
		t.Fatal("cross-group read", err)
	}
	if _, err := h.ReadRunResult(ctx, "t", "worker", peer.RunID, 0, 1); !errors.Is(err, ErrForbidden) {
		t.Fatal("grant escaped handoff", err)
	}
}

func TestHandoffLostAcknowledgementAndCancelledDuringCreate(t *testing.T) {
	t.Run("source ends before cancellation transaction", func(t *testing.T) {
		s, h, _, source := handoffFixture(t)
		ctx := context.Background()
		work := sendWork(t, s, "admin", source.RunID, "late-cancel", "worker")
		finishGoalRun(t, h, source, "succeeded")
		// The native call may have passed Host's active check before the end event.
		// The repository must revalidate the source in the mutation transaction.
		if err := s.cancelHandoff(ctx, "t", "admin", "group", work.ID, "late cancellation", source.RunID); !errors.Is(err, ErrForbidden) {
			t.Fatal("ended source cancelled work", err)
		}
		if w := handoffState(t, s, work.ID); w.State != "open" {
			t.Fatal("rejected cancellation changed work", w)
		}
		if err := s.CancelHandoff(ctx, "t", "main", "group", work.ID, "user cancellation"); err != nil {
			t.Fatal("trusted user cancellation rejected", err)
		}
	})
	t.Run("lost acknowledgement", func(t *testing.T) {
		s, h, rt, source := handoffFixture(t)
		ctx := context.Background()
		work := sendWork(t, s, "admin", source.RunID, "lost", "worker")
		rt.prompt = func(protocol.PromptRequest) error { return errors.New("lost acknowledgement") }
		if _, err := h.DrainDeliveries(ctx); err == nil {
			t.Fatal("expected uncertainty")
		}
		if again := sendWork(t, s, "admin", source.RunID, "lost", "worker"); again.ID != work.ID {
			t.Fatal("duplicate identity")
		}
		handoffDrain(t, h)
		if len(rt.prompts) != 2 {
			t.Fatal("accepted replayed")
		}
		finishGoalRun(t, h, source, "succeeded")
		handoffDrain(t, h)
		if w := handoffState(t, s, work.ID); w.State != "open" || w.Outcome != "interrupted" {
			t.Fatal(w)
		}
	})
	t.Run("cancel during creation", func(t *testing.T) {
		s, h, rt, source := handoffFixture(t)
		work := sendWork(t, s, "admin", source.RunID, "cancel-create", "worker")
		rt.create = func(ctx context.Context, q protocol.SessionRequest) (protocol.SessionResponse, error) {
			if err := s.CancelHandoff(ctx, "t", "main", "group", work.ID, "cancel before dispatch"); err != nil {
				t.Fatal(err)
			}
			return protocol.SessionResponse{SessionID: q.SessionID}, nil
		}
		handoffDrain(t, h)
		if len(rt.prompts) != 1 {
			t.Fatal("cancelled handoff prompted")
		}
		run, err := s.Run(context.Background(), "t", work.Delivery)
		if err != nil || run.State != "failed" {
			t.Fatal(run, err)
		}
	})
}

func TestHandoffPendingMembershipRevocationAndGoalCancellation(t *testing.T) {
	s, h, rt, source := handoffFixture(t)
	ctx := context.Background()
	work := sendWork(t, s, "admin", source.RunID, "pending", "worker")
	finishGoalRun(t, h, source, "succeeded")
	g, err := s.Group(ctx, "t", "main", "group")
	if err != nil {
		t.Fatal(err)
	}
	g.Members = []string{"admin", "other"}
	if err = s.UpdateGroup(ctx, "main", g); err != nil {
		t.Fatal(err)
	}
	handoffDrain(t, h)
	handoffDrain(t, h)
	if w := handoffState(t, s, work.ID); w.State != "cancelled" {
		t.Fatal(w)
	}
	for _, p := range rt.prompts {
		if p.RunID == work.Delivery {
			t.Fatal("removed member received work")
		}
	}
	s2, g2 := groupFixture(t)
	g2.Members = append(g2.Members, "other")
	if err := s2.UpdateGroup(ctx, "main", g2); err != nil {
		t.Fatal(err)
	}
	goal := goalStart(t, s2, goalDraft(t, s2))
	rt2 := &testRuntime{}
	h2 := NewHost(s2, rt2)
	defer h2.Disconnect()
	handoffDrain(t, h2)
	root := rt2.prompts[0]
	child := sendWork(t, s2, "worker", root.RunID, "child", "other")
	finishGoalRun(t, h2, root, "succeeded")
	handoffDrain(t, h2)
	finishGoalRun(t, h2, promptFor(t, rt2, child.Delivery), "succeeded")
	handoffDrain(t, h2)
	var back string
	if err := s2.db.QueryRow("SELECT return_delivery FROM handoff_batches WHERE source_run=?", root.RunID).Scan(&back); err != nil {
		t.Fatal(err)
	}
	if _, err := goalCommand(s2, goal, "cancel", true); err != nil {
		t.Fatal(err)
	}
	handoffDrain(t, h2)
	if len(rt2.aborts) != 1 || rt2.aborts[0].RunID != back {
		t.Fatal("goal did not abort continuation", rt2.aborts)
	}
}

func TestHandoffV6BackupAndRestartPending(t *testing.T) {
	ctx := context.Background()
	path := versionOneFixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("PRAGMA foreign_keys=OFF;" + migrationV2 + ";" + migrationV3 + ";" + migrationV4 + ";" + migrationV5 + ";" + migrationV6 + ";PRAGMA user_version=6"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.CreateGroup(ctx, "main", Group{Team: "t", ID: "group", Name: "Group", Admin: "main", Members: []string{"main", "worker"}}); err != nil {
		t.Fatal(err)
	}
	post(t, s, "source", "delegate")
	rt := &testRuntime{}
	h := NewHost(s, rt)
	handoffDrain(t, h)
	source := rt.prompts[0]
	work := sendWork(t, s, "main", source.RunID, "restart", "worker")
	finishGoalRun(t, h, source, "succeeded")
	h.Disconnect()
	s.Close()
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	h = NewHost(s, rt)
	defer h.Disconnect()
	handoffDrain(t, h)
	if len(rt.prompts) != 2 || rt.prompts[1].RunID != work.Delivery {
		t.Fatal("pending lost or duplicated", rt.prompts)
	}
	handoffDrain(t, h)
	if len(rt.prompts) != 2 {
		t.Fatal("accepted replayed")
	}
	backups, _ := filepath.Glob(path + ".backups/v6-*.db")
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	backup, err := inspectBackup(ctx, backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var version int
	backup.db.QueryRow("PRAGMA user_version").Scan(&version)
	if version != 6 {
		t.Fatal(version)
	}
}
func sendWork(t *testing.T, s *Store, actor, source, key, target string) Handoff {
	t.Helper()
	w, err := s.SendHandoff(context.Background(), "t", actor, source, protocol.GroupHandoffCommand{RequestID: key, Target: target, Message: "check " + key})
	if err != nil {
		t.Fatal(err)
	}
	return w
}
func handoffDrain(t *testing.T, h *Host) {
	t.Helper()
	if _, err := h.DrainDeliveries(context.Background()); err != nil {
		t.Fatal(err)
	}
}
func handoffState(t *testing.T, s *Store, id string) Handoff {
	t.Helper()
	all, err := s.Handoffs(context.Background(), "t", "main", "group", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range all {
		if h.ID == id {
			return h
		}
	}
	t.Fatal("missing handoff")
	return Handoff{}
}
func promptFor(t *testing.T, rt *testRuntime, id string) protocol.PromptRequest {
	t.Helper()
	for _, p := range rt.prompts {
		if p.RunID == id {
			return p
		}
	}
	t.Fatal("missing prompt", id)
	return protocol.PromptRequest{}
}

func TestHandoffNestedSiblingsReturnOnceAndDoNotGrantAdmin(t *testing.T) {
	s, h, rt, source := handoffFixture(t)
	ctx := context.Background()
	a := sendWork(t, s, "admin", source.RunID, "first", "worker")
	b := sendWork(t, s, "admin", source.RunID, "second", "other")
	again := sendWork(t, s, "admin", source.RunID, "first", "worker")
	if again.ID != a.ID {
		t.Fatal("retry duplicated")
	}
	if _, err := s.SendHandoff(ctx, "t", "admin", source.RunID, protocol.GroupHandoffCommand{RequestID: "first", Target: "worker", Message: "changed"}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	handoffDrain(t, h)
	childSource := promptFor(t, rt, a.Delivery)
	nested := sendWork(t, s, "worker", childSource.RunID, "nested", "other")
	if _, err := s.SendHandoff(ctx, "t", "worker", childSource.RunID, protocol.GroupHandoffCommand{RequestID: "cycle", Target: "admin", Message: "loop"}); !errors.Is(err, ErrHandoffCycle) {
		t.Fatal("upstream cycle", err)
	}
	if _, err := s.PostGroup(ctx, "t", "worker", "group", "forged-admin", "@other escape"); !errors.Is(err, ErrForbidden) {
		t.Fatal("handoff granted admin", err)
	}
	if _, err := s.ContextBinding(ctx, "t", "worker", groupContextID("t", "group", "other")); !errors.Is(err, ErrForbidden) {
		t.Fatal("handoff granted peer transcript", err)
	}
	finishGoalRun(t, h, source, "succeeded")
	finishGoalRun(t, h, childSource, "succeeded")
	finishGoalRun(t, h, promptFor(t, rt, b.Delivery), "succeeded")
	handoffDrain(t, h)
	if handoffState(t, s, a.ID).State != "open" || handoffState(t, s, b.ID).State != "settled" {
		t.Fatal("parent settled before child")
	}
	finishGoalRun(t, h, promptFor(t, rt, nested.Delivery), "succeeded")
	handoffDrain(t, h)
	var workerReturn string
	if err := s.db.QueryRow("SELECT return_delivery FROM handoff_batches WHERE source_run=?", childSource.RunID).Scan(&workerReturn); err != nil {
		t.Fatal(err)
	}
	if handoffState(t, s, a.ID).State != "open" {
		t.Fatal("parent settled before continuation")
	}
	finishGoalRun(t, h, promptFor(t, rt, workerReturn), "succeeded")
	handoffDrain(t, h)
	if w := handoffState(t, s, a.ID); w.State != "settled" || w.ResultRun != workerReturn {
		t.Fatal(w)
	}
	var rootReturn string
	if err := s.db.QueryRow("SELECT return_delivery FROM handoff_batches WHERE source_run=?", source.RunID).Scan(&rootReturn); err != nil {
		t.Fatal(err)
	}
	finishGoalRun(t, h, promptFor(t, rt, rootReturn), "succeeded")
	count := len(rt.prompts)
	handoffDrain(t, h)
	handoffDrain(t, h)
	if len(rt.prompts) != count || count != 6 {
		t.Fatal("duplicate/missing work", count, len(rt.prompts))
	}
	// A settled native turn no longer has authority to create work.
	if _, err := s.SendHandoff(ctx, "t", "admin", source.RunID, protocol.GroupHandoffCommand{RequestID: "late", Target: "worker", Message: "late"}); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}

func TestHandoffCancellationLateResultAndUnknownDoNotReplay(t *testing.T) {
	s, h, rt, source := handoffFixture(t)
	ctx := context.Background()
	work := sendWork(t, s, "admin", source.RunID, "stop", "worker")
	handoffDrain(t, h)
	if err := s.CancelHandoff(ctx, "t", "other", "group", work.ID, "not mine"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if err := s.CancelHandoff(ctx, "t", "main", "group", work.ID, "user ended wait"); err != nil {
		t.Fatal(err)
	}
	handoffDrain(t, h)
	if len(rt.aborts) != 1 {
		t.Fatal("cancel missing abort", rt.aborts)
	}
	finishGoalRun(t, h, promptFor(t, rt, work.Delivery), "succeeded") // late completion wins Run receipt only
	finishGoalRun(t, h, source, "succeeded")
	handoffDrain(t, h)
	if w := handoffState(t, s, work.ID); w.State != "cancelled" || w.ResultRun != "" {
		t.Fatal("late answer resettled wait", w)
	}
	if len(rt.prompts) != 3 {
		t.Fatal("missing explicit cancelled return", len(rt.prompts))
	}
	h.Disconnect()
	next := NewHost(s, rt)
	defer next.Disconnect()
	handoffDrain(t, next)
	if len(rt.prompts) != 3 {
		t.Fatal("unknown return replayed")
	}
}

func TestGoalWaitsForHandoffContinuation(t *testing.T) {
	s, g := groupFixture(t)
	g.Members = append(g.Members, "other")
	if err := s.UpdateGroup(context.Background(), "main", g); err != nil {
		t.Fatal(err)
	}
	goal := goalStart(t, s, goalDraft(t, s))
	rt := &testRuntime{}
	h := NewHost(s, rt)
	defer h.Disconnect()
	handoffDrain(t, h)
	source := rt.prompts[0]
	work := sendWork(t, s, "worker", source.RunID, "support", "other")
	finishGoalRun(t, h, source, "succeeded")
	handoffDrain(t, h)
	if _, err := goalCommand(s, goal, "pass", true); !errors.Is(err, ErrGoalWork) {
		t.Fatal("passed while waiting", err)
	}
	finishGoalRun(t, h, promptFor(t, rt, work.Delivery), "succeeded")
	handoffDrain(t, h)
	var back string
	if err := s.db.QueryRow("SELECT return_delivery FROM handoff_batches WHERE source_run=?", source.RunID).Scan(&back); err != nil {
		t.Fatal(err)
	}
	if _, err := goalCommand(s, goal, "pass", true); !errors.Is(err, ErrGoalWork) {
		t.Fatal("passed before continuation finished", err)
	}
	finishGoalRun(t, h, promptFor(t, rt, back), "succeeded")
	handoffDrain(t, h)
	if _, err := goalCommand(s, goal, "pass", true); err != nil {
		t.Fatal(err)
	}
}
