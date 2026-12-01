package queue

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sable/internal/protocol"
)

func TestQueueSnapshotsKeepAttachmentPresentationImmutable(t *testing.T) {
	c := NewCoordinator(Options{})
	defer c.Close()
	p := &protocol.MessagePresentation{Text: "draft", Attachments: []protocol.TextAttachment{{Name: "note.txt", Content: "original"}}, ImageNames: []string{"image.png"}, ImageWorkspace: []bool{true}}
	if _, _, err := c.Enqueue("s", QueuedMessage{Text: "expanded", Presentation: p}); err != nil {
		t.Fatal(err)
	}
	p.Attachments[0].Content = "changed"
	p.ImageNames[0], p.ImageWorkspace[0] = "changed.png", false
	first := c.Snapshot("s")
	if first[0].Presentation.Attachments[0].Content != "original" || first[0].Presentation.ImageNames[0] != "image.png" || !first[0].Presentation.ImageWorkspace[0] {
		t.Fatal("queued draft changed after enqueue")
	}
	first[0].Presentation.Attachments[0].Content = "changed again"
	first[0].Presentation.ImageNames[0], first[0].Presentation.ImageWorkspace[0] = "changed-again.png", false
	last := c.Snapshot("s")[0].Presentation
	if last.Attachments[0].Content != "original" || last.ImageNames[0] != "image.png" || !last.ImageWorkspace[0] {
		t.Fatal("snapshot changed queued draft")
	}
}

type fakeDispatcher struct {
	mu          sync.Mutex
	dispatched  []QueuedMessage
	steered     []QueuedMessage
	aborted     []string
	dispatchCh  chan QueuedMessage
	steerErr    error
	abortErr    error
	dispatchErr error
	nextRunSeq  int
}

func newFakeDispatcher() *fakeDispatcher {
	return &fakeDispatcher{dispatchCh: make(chan QueuedMessage, 16)}
}

func (f *fakeDispatcher) Dispatch(_ context.Context, _ string, item QueuedMessage) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dispatchErr != nil {
		return "", f.dispatchErr
	}
	f.nextRunSeq++
	f.dispatched = append(f.dispatched, item)
	select {
	case f.dispatchCh <- item:
	default:
	}
	return fmt.Sprintf("run-%d", f.nextRunSeq), nil
}

func (f *fakeDispatcher) Steer(_ context.Context, _, _ string, item QueuedMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.steerErr != nil {
		return f.steerErr
	}
	f.steered = append(f.steered, item)
	return nil
}

func (f *fakeDispatcher) Abort(_ context.Context, _, runID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.abortErr != nil {
		return f.abortErr
	}
	f.aborted = append(f.aborted, runID)
	return nil
}

func TestQueueEnqueueIdempotentReorderCancelClear(t *testing.T) {
	var changed atomic.Int32
	c := NewCoordinator(Options{
		SettleGrace: 30 * time.Millisecond,
		OnChanged:   func(string) { changed.Add(1) },
	})
	defer c.Close()

	m1, added, err := c.Enqueue("s1", QueuedMessage{ID: "m1", Text: "first"})
	if err != nil || !added || m1.ID != "m1" {
		t.Fatalf("enqueue m1: added=%v err=%v", added, err)
	}
	// Duplicate ID must be idempotent.
	dup, added, err := c.Enqueue("s1", QueuedMessage{ID: "m1", Text: "duplicate"})
	if err != nil || added || dup.Text != "first" {
		t.Fatalf("duplicate enqueue: added=%v text=%q err=%v", added, dup.Text, err)
	}

	_, _, _ = c.Enqueue("s1", QueuedMessage{ID: "m2", Text: "second"})
	_, _, _ = c.Enqueue("s1", QueuedMessage{ID: "m3", Text: "third"})

	if !c.Move("s1", 2, 0) {
		t.Fatal("Move(2,0) failed")
	}
	snap := c.Snapshot("s1")
	if len(snap) != 3 || snap[0].ID != "m3" || snap[1].ID != "m1" || snap[2].ID != "m2" {
		t.Fatalf("unexpected order after Move: %+v", snap)
	}

	if !c.Cancel("s1", "m1") {
		t.Fatal("Cancel(m1) failed")
	}
	if c.Cancel("s1", "missing") {
		t.Fatal("Cancel(missing) should return false")
	}
	snap = c.Snapshot("s1")
	if len(snap) != 2 || snap[0].ID != "m3" || snap[1].ID != "m2" {
		t.Fatalf("unexpected order after Cancel: %+v", snap)
	}

	if cleared := c.Clear("s1"); cleared != 2 {
		t.Fatalf("Clear returned %d, want 2", cleared)
	}
	if c.Len("s1") != 0 {
		t.Fatalf("Len=%d after Clear", c.Len("s1"))
	}
	if changed.Load() == 0 {
		t.Fatal("expected OnChanged callbacks")
	}
}

func TestSettleGraceAndCollabGate(t *testing.T) {
	disp := newFakeDispatcher()
	var collabPending atomic.Bool
	collabPending.Store(true)

	c := NewCoordinator(Options{
		Dispatcher:       disp,
		SettleGrace:      25 * time.Millisecond,
		HasPendingCollab: func(string) bool { return collabPending.Load() },
	})
	defer c.Close()

	c.OnRunStart("s1", "run-0")
	_, _, _ = c.Enqueue("s1", QueuedMessage{ID: "m1", Text: "next step"})
	c.OnSessionEnd("s1", "run-0", "succeeded")

	// While collaboration children are still pending, auto-dispatch must wait.
	select {
	case got := <-disp.dispatchCh:
		t.Fatalf("dispatched prematurely while collab pending: %+v", got)
	case <-time.After(60 * time.Millisecond):
	}

	// Once collaboration settles, the settle grace timer fires and dispatches m1.
	collabPending.Store(false)
	c.OnCollabSettled("s1")

	select {
	case got := <-disp.dispatchCh:
		if got.ID != "m1" {
			t.Fatalf("got %q, want m1", got.ID)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for auto-dispatch after collab settled")
	}
}

func TestSteerAndErrRunNotActiveFallback(t *testing.T) {
	disp := newFakeDispatcher()
	c := NewCoordinator(Options{Dispatcher: disp, SettleGrace: 2 * time.Second})
	defer c.Close()

	c.OnRunStart("s1", "run-1")
	_, _, _ = c.Enqueue("s1", QueuedMessage{ID: "m1", Text: "steer me"})
	_, _, _ = c.Enqueue("s1", QueuedMessage{ID: "m2", Text: "fallback me"})

	// Happy steer into active run.
	if err := c.PromoteNow(context.Background(), "s1", "m1", PromoteSteer); err != nil {
		t.Fatalf("PromoteSteer failed: %v", err)
	}
	disp.mu.Lock()
	steeredCount := len(disp.steered)
	disp.mu.Unlock()
	if steeredCount != 1 {
		t.Fatalf("steered=%d, want 1", steeredCount)
	}

	// Race fallback: Steer returns ErrRunNotActive -> immediately dispatches new run.
	disp.mu.Lock()
	disp.steerErr = ErrRunNotActive
	disp.mu.Unlock()

	if err := c.PromoteNow(context.Background(), "s1", "m2", PromoteSteer); err != nil {
		t.Fatalf("PromoteSteer fallback failed: %v", err)
	}
	select {
	case got := <-disp.dispatchCh:
		if got.ID != "m2" {
			t.Fatalf("fallback dispatched %q, want m2", got.ID)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("expected immediate fallback dispatch on ErrRunNotActive")
	}

	// Non-race error preserves the message at the front of the queue.
	_, _, _ = c.Enqueue("s1", QueuedMessage{ID: "m3", Text: "keep me"})
	c.OnRunStart("s1", "run-2")
	disp.mu.Lock()
	disp.steerErr = errors.New("network error")
	disp.mu.Unlock()

	if err := c.PromoteNow(context.Background(), "s1", "m3", PromoteSteer); err == nil {
		t.Fatal("expected steer error")
	}
	snap := c.Snapshot("s1")
	if len(snap) != 1 || snap[0].ID != "m3" {
		t.Fatalf("expected m3 restored to queue, got %+v", snap)
	}
}

func TestCutInInterruptsActiveRunWithZeroGrace(t *testing.T) {
	disp := newFakeDispatcher()
	// Use a very long grace timer to prove CutIn bypasses the 2s settle grace.
	c := NewCoordinator(Options{Dispatcher: disp, SettleGrace: 10 * time.Second})
	defer c.Close()

	c.OnRunStart("s1", "run-active")
	_, _, _ = c.Enqueue("s1", QueuedMessage{ID: "m1", Text: "first"})
	_, _, _ = c.Enqueue("s1", QueuedMessage{ID: "m2", Text: "urgent cut-in"})

	if err := c.CutIn(context.Background(), "s1", "m2"); err != nil {
		t.Fatalf("CutIn failed: %v", err)
	}
	disp.mu.Lock()
	aborted := append([]string{}, disp.aborted...)
	disp.mu.Unlock()
	if len(aborted) != 1 || aborted[0] != "run-active" {
		t.Fatalf("expected abort of run-active, got %v", aborted)
	}

	// m2 should now be at index 0 waiting for run-active to end.
	snap := c.Snapshot("s1")
	if len(snap) != 2 || snap[0].ID != "m2" {
		t.Fatalf("expected m2 at front, got %+v", snap)
	}

	// When aborted run ends with outcome="cancelled", m2 dispatches immediately.
	c.OnSessionEnd("s1", "run-active", "cancelled")

	select {
	case got := <-disp.dispatchCh:
		if got.ID != "m2" {
			t.Fatalf("dispatched %q, want m2", got.ID)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("expected zero-grace immediate dispatch after CutIn abort")
	}
	if c.Len("s1") != 1 || c.Snapshot("s1")[0].ID != "m1" {
		t.Fatalf("expected m1 remaining, got %+v", c.Snapshot("s1"))
	}
}

func TestCutInRaceFallbackWhenRunAlreadyEnded(t *testing.T) {
	disp := newFakeDispatcher()
	disp.abortErr = ErrRunNotActive
	c := NewCoordinator(Options{Dispatcher: disp, SettleGrace: 10 * time.Second})
	defer c.Close()

	c.OnRunStart("s1", "run-ending")
	_, _, _ = c.Enqueue("s1", QueuedMessage{ID: "m1", Text: "immediate"})

	if err := c.CutIn(context.Background(), "s1", "m1"); err != nil {
		t.Fatalf("CutIn race fallback failed: %v", err)
	}
	select {
	case got := <-disp.dispatchCh:
		if got.ID != "m1" {
			t.Fatalf("got %q, want m1", got.ID)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("expected immediate dispatch when Abort returns ErrRunNotActive")
	}
}

func TestUserStopSuppressesAutoDispatch(t *testing.T) {
	disp := newFakeDispatcher()
	c := NewCoordinator(Options{Dispatcher: disp, SettleGrace: 20 * time.Millisecond})
	defer c.Close()

	c.OnRunStart("s1", "run-1")
	_, _, _ = c.Enqueue("s1", QueuedMessage{ID: "m1", Text: "queued"})

	c.OnUserStop("s1")
	c.OnSessionEnd("s1", "run-1", "cancelled")
	if !c.IsAutoPaused("s1") {
		t.Fatal("expected IsAutoPaused=true after user stop")
	}

	select {
	case got := <-disp.dispatchCh:
		t.Fatalf("should NOT auto-dispatch after explicit user stop: %+v", got)
	case <-time.After(70 * time.Millisecond):
	}
	// Queued message must still be preserved for user inspection/action.
	if c.Len("s1") != 1 {
		t.Fatalf("expected queued message preserved, len=%d", c.Len("s1"))
	}

	// Explicit ResumeAutoDispatch re-enables dispatch.
	c.ResumeAutoDispatch("s1")
	if c.IsAutoPaused("s1") {
		t.Fatal("expected IsAutoPaused=false after ResumeAutoDispatch")
	}
	select {
	case got := <-disp.dispatchCh:
		if got.ID != "m1" {
			t.Fatalf("got %q, want m1", got.ID)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("expected dispatch after ResumeAutoDispatch")
	}
}

func TestConcurrentQueueOperationsRace(t *testing.T) {
	disp := newFakeDispatcher()
	c := NewCoordinator(Options{Dispatcher: disp, SettleGrace: 10 * time.Millisecond})
	defer c.Close()

	c.OnRunStart("s1", "run-0")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("m-%d", i)
			_, _, _ = c.Enqueue("s1", QueuedMessage{ID: id, Text: id})
			_ = c.Snapshot("s1")
			if i%3 == 0 {
				c.Cancel("s1", id)
			}
			if i%4 == 0 {
				c.Move("s1", 0, 1)
			}
		}(i)
	}
	wg.Wait()
	c.OnSessionEnd("s1", "run-0", "succeeded")
	time.Sleep(40 * time.Millisecond)
}
