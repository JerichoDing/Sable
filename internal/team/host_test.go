package team

import (
	"context"
	"errors"
	"sable/internal/protocol"
	"sync"
	"testing"
)

type testRuntime struct {
	mu      sync.Mutex
	creates []protocol.SessionRequest
	prompts []protocol.PromptRequest
	aborts  []protocol.AbortRequest
	create  func(context.Context, protocol.SessionRequest) (protocol.SessionResponse, error)
	prompt  func(protocol.PromptRequest) error
	status  func(protocol.RunStatusRequest) (protocol.RunStatusResponse, error)
}

func (r *testRuntime) RunStatus(_ context.Context, p protocol.RunStatusRequest) (protocol.RunStatusResponse, error) {
	return r.status(p)
}

func (r *testRuntime) CreateSession(c context.Context, p protocol.SessionRequest) (protocol.SessionResponse, error) {
	r.mu.Lock()
	r.creates = append(r.creates, p)
	r.mu.Unlock()
	if r.create != nil {
		return r.create(c, p)
	}
	return protocol.SessionResponse{SessionID: p.SessionID}, nil
}
func (r *testRuntime) Prompt(c context.Context, p protocol.PromptRequest) error {
	r.mu.Lock()
	r.prompts = append(r.prompts, p)
	r.mu.Unlock()
	if r.prompt != nil {
		return r.prompt(p)
	}
	return nil
}
func (r *testRuntime) Abort(c context.Context, p protocol.AbortRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.aborts = append(r.aborts, p)
	return nil
}

func TestHostScopeDedupAndEarlyTerminal(t *testing.T) {
	s, _ := fixture(t)
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	runtime.prompt = func(p protocol.PromptRequest) error {
		if err := h.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, SessionID: p.SessionID, RunID: p.RunID, Outcome: "succeeded"}); err != nil {
			return err
		}
		return errors.New("acknowledgement lost after terminal")
	}
	for i := 0; i < 2; i++ {
		r, err := h.Submit(context.Background(), "t", "worker", "c", "run", "request", Prompt{Text: "hello"})
		if err != nil || r.State != "succeeded" {
			t.Fatalf("terminal lost: %+v %v", r, err)
		}
	}
	if len(runtime.prompts) != 1 || len(runtime.creates) != 1 {
		t.Fatal("duplicate dispatch")
	}
	scope := runtime.creates[0].Scope
	if scope == nil || scope.TeamID != "t" || scope.BotID != "worker" || scope.ContextID != "c" {
		t.Fatalf("wrong scope %+v", scope)
	}
	binding, err := s.ContextBinding(context.Background(), "t", "main", "c")
	if err != nil || binding.SessionID != runtime.creates[0].SessionID {
		t.Fatal("session ID not durable", binding, err)
	}
}

func TestHostCancelDuringCreateNeverPrompts(t *testing.T) {
	s, _ := fixture(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	runtime := &testRuntime{create: func(ctx context.Context, p protocol.SessionRequest) (protocol.SessionResponse, error) {
		close(entered)
		<-release
		return protocol.SessionResponse{SessionID: p.SessionID}, nil
	}}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	done := make(chan error, 1)
	go func() {
		_, err := h.Submit(context.Background(), "t", "worker", "c", "run", "request", Prompt{Text: "hello"})
		done <- err
	}()
	<-entered
	if err := h.Cancel(context.Background(), "t", "worker", "run"); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(runtime.prompts) != 0 {
		t.Fatal("late create started cancelled prompt")
	}
	r, err := s.Run(context.Background(), "t", "run")
	if err != nil || r.State != "cancelled" {
		t.Fatal(r, err)
	}
}

func TestHostCancelWaitsForTerminalAndRejectsForeignEvents(t *testing.T) {
	s, _ := fixture(t)
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	ctx := context.Background()
	if _, err := h.Submit(ctx, "t", "worker", "c", "run", "request", Prompt{Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Cancel(ctx, "t", "unknown", "run"); !errors.Is(err, ErrForbidden) {
		t.Fatal("unknown cancellation", err)
	}
	if err := h.Cancel(ctx, "t", "worker", "run"); err != nil {
		t.Fatal(err)
	}
	r, _ := s.Run(ctx, "t", "run")
	if r.State != "cancelling" {
		t.Fatal("abort ack treated as terminal", r)
	}
	p := runtime.prompts[0]
	for _, e := range []protocol.Event{
		{Type: protocol.EventSessionEnd, SessionID: p.SessionID, RunID: "old", Outcome: "succeeded"},
		{Type: protocol.EventSessionEnd, SessionID: "other", RunID: p.RunID, Outcome: "succeeded"},
		{Type: protocol.EventSessionEnd, SessionID: p.SessionID, RunID: p.RunID, Outcome: "succeeded", Replay: true},
	} {
		if err := h.HandleEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	r, _ = s.Run(ctx, "t", "run")
	if r.State != "cancelling" {
		t.Fatal("foreign event changed state", r)
	}
	if err := h.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, SessionID: p.SessionID, RunID: p.RunID, Outcome: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	r, _ = s.Run(ctx, "t", "run")
	if r.State != "succeeded" {
		t.Fatal("actual outcome overwritten by cancel", r)
	}
}

func TestHostDisconnectAndNewHostDoNotReplay(t *testing.T) {
	s, _ := fixture(t)
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	ctx := context.Background()
	if _, err := h.Submit(ctx, "t", "worker", "c", "run", "request", Prompt{Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Disconnect(); err != nil {
		t.Fatal(err)
	}
	p := runtime.prompts[0]
	if err := h.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, SessionID: p.SessionID, RunID: p.RunID, Outcome: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	next := NewHost(s, runtime)
	defer next.Disconnect()
	r, err := next.Submit(ctx, "t", "worker", "c", "new-id", "request", Prompt{Text: "hello"})
	if err != nil || r.State != "interrupted" || len(runtime.prompts) != 1 {
		t.Fatal("reconnect repeated uncertain work", r, err)
	}
	if _, err = next.Submit(ctx, "t", "worker", "c", "another", "another", Prompt{Text: "new"}); err == nil {
		t.Fatal("uncertain context accepted work")
	}
}

func TestHostReconcileRequiresMatchingDurableOutcome(t *testing.T) {
	s, _ := fixture(t)
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	ctx := context.Background()
	if _, err := h.Submit(ctx, "t", "worker", "c", "run", "request", Prompt{Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Disconnect(); err != nil {
		t.Fatal(err)
	}
	next := NewHost(s, runtime)
	defer next.Disconnect()
	calls := 0
	state, wrong := "unknown", false
	runtime.status = func(p protocol.RunStatusRequest) (protocol.RunStatusResponse, error) {
		calls++
		if p.Scope.BotID != "worker" || p.Scope.ContextID != "c" {
			t.Fatal("scope not resolved from store", p)
		}
		if wrong {
			p.RunID = "other"
		}
		return protocol.RunStatusResponse{SessionID: p.SessionID, RunID: p.RunID, State: state}, nil
	}
	if _, err := next.Reconcile(ctx, "t", "intruder", "run"); !errors.Is(err, ErrForbidden) || calls != 0 {
		t.Fatal("unauthorized query", err, calls)
	}
	for _, uncertain := range []string{"unknown", "accepted"} {
		state = uncertain
		r, err := next.Reconcile(ctx, "t", "worker", "run")
		if err != nil || r.State != "interrupted" {
			t.Fatal("unknown outcome released run", r, err)
		}
	}
	state, wrong = "succeeded", true
	if _, err := next.Reconcile(ctx, "t", "worker", "run"); !errors.Is(err, ErrConflict) {
		t.Fatal("foreign receipt accepted", err)
	}
	wrong = false
	for i := 0; i < 2; i++ {
		r, err := next.Reconcile(ctx, "t", "main", "run")
		if err != nil || r.State != "succeeded" {
			t.Fatal(r, err)
		}
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM run_events WHERE kind='succeeded'").Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate terminal", count, err)
	}
	if len(runtime.prompts) != 1 {
		t.Fatal("reconciliation dispatched work")
	}
}

func TestHostReconcileAttachedRunDetachesAfterTerminalCommit(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	state := "interrupted"
	runtime := &testRuntime{status: func(req protocol.RunStatusRequest) (protocol.RunStatusResponse, error) {
		return protocol.RunStatusResponse{SessionID: req.SessionID, RunID: req.RunID, State: state}, nil
	}}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	if _, err := h.Submit(ctx, "t", "worker", "c", "run", "request", Prompt{Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	if r, err := h.Reconcile(ctx, "t", "worker", "run"); err != nil || r.State != "interrupted" {
		t.Fatal(r, err)
	}
	if _, err := h.Abandon(ctx, "t", "main", "run", "resolve", "still attached"); err == nil {
		t.Fatal("uncertain receipt released the attachment")
	}
	state = "succeeded"
	if _, err := s.db.Exec(`CREATE TRIGGER fail_terminal BEFORE INSERT ON run_events WHEN NEW.kind='succeeded' BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if r, err := h.Reconcile(ctx, "t", "worker", "run"); err == nil || r.State != "interrupted" {
		t.Fatal("failed receipt write published an outcome", r, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail_terminal`); err != nil {
		t.Fatal(err)
	}
	p := runtime.prompts[0]
	end := protocol.Event{Type: protocol.EventSessionEnd, SessionID: p.SessionID, RunID: p.RunID, Outcome: "needs_attention"}
	if err := h.HandleEvent(end); err != nil {
		t.Fatal(err)
	}
	if r, err := s.Run(ctx, "t", "run"); err != nil || r.State != "needs_attention" {
		t.Fatal("failed receipt write lost the live attachment", r, err)
	}
	if r, err := h.Reconcile(ctx, "t", "worker", "run"); err != nil || r.State != "succeeded" {
		t.Fatal(r, err)
	}
	end.Outcome = "succeeded"
	if err := h.HandleEvent(end); err != nil {
		t.Fatal("late event after committed receipt", err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM run_events WHERE run_id='run' AND kind='succeeded'`).Scan(&count); err != nil || count != 1 {
		t.Fatal("expected one committed terminal event", count, err)
	}
}

func TestHostReconcileAddsSDKReferencesOnceAndRejectsReassignment(t *testing.T) {
	s, _ := fixture(t)
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	ctx := context.Background()
	if _, err := h.Submit(ctx, "t", "worker", "c", "run", "request", Prompt{Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Disconnect(); err != nil {
		t.Fatal(err)
	}
	next := NewHost(s, runtime)
	defer next.Disconnect()
	state := "interrupted"
	refs := []protocol.RunMessageRef{{EntryID: "sdk-user", Role: "user"}}
	runtime.status = func(p protocol.RunStatusRequest) (protocol.RunStatusResponse, error) {
		return protocol.RunStatusResponse{SessionID: p.SessionID, RunID: p.RunID, State: state, Messages: refs}, nil
	}
	for i := 0; i < 2; i++ {
		if _, err := next.Reconcile(ctx, "t", "main", "run"); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM run_events").Scan(&count); err != nil || count != 3 {
		t.Fatal("duplicate reconciliation appended events", count, err)
	}
	refs[0].Role = "assistant"
	if _, err := next.Reconcile(ctx, "t", "main", "run"); !errors.Is(err, ErrConflict) {
		t.Fatal("message role reassigned", err)
	}
	refs[0].Role = "user"
	refs = append(refs, protocol.RunMessageRef{EntryID: "sdk-assistant", Role: "assistant"})
	state = "succeeded"
	r, err := next.Reconcile(ctx, "t", "main", "run")
	if err != nil || r.State != "succeeded" {
		t.Fatal(r, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM message_ledger").Scan(&count); err != nil || count != 2 {
		t.Fatal("references lost or duplicated", count, err)
	}
}

func TestHostManualModelControlsExcludeBackground(t *testing.T) {
	s, _ := fixture(t)
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	for _, tc := range []struct {
		name       string
		background bool
		grant      *protocol.AutomationGrant
	}{
		{name: "team delivery", background: true}, {name: "automation grant", grant: &protocol.AutomationGrant{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run, err := h.submitIntent(context.Background(), "t", "worker", "c", "override", "override", "", Prompt{Text: "private controls", ServiceTier: "priority", Automation: tc.grant}, "", "", tc.background)
			if err == nil || run.ID != "" || len(runtime.creates) != 0 || len(runtime.prompts) != 0 {
				t.Fatalf("private override escaped into background delivery: %+v, %v", run, err)
			}
		})
	}
	for _, b := range []Context{{Kind: "group"}, {Kind: "direct", AutomationTask: "scheduled"}} {
		if b.sessionRequest(true, nil).DirectModelControls {
			t.Fatalf("context exposes private controls: %+v", b)
		}
	}
}
