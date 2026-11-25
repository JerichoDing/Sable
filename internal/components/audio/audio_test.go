package audio

import (
	"errors"
	"sync"
	"testing"
	"time"
)

type fakePlayer struct {
	mu     sync.Mutex
	events []Event
	err    error
	closed bool
}

func (f *fakePlayer) Play(e Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return errors.New("closed")
	}
	f.events = append(f.events, e)
	return f.err
}

func (f *fakePlayer) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}

func (f *fakePlayer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.events)
}

func TestServiceDefaultOffToggleAndClose(t *testing.T) {
	fp := &fakePlayer{}
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	svc := New(fp, Options{Now: func() time.Time { return now }})

	if svc.Enabled() {
		t.Fatal("click sounds must default to OFF")
	}
	if err := svc.Play(EventPress); err != nil {
		t.Fatalf("Play while disabled returned error: %v", err)
	}
	if fp.count() != 0 {
		t.Fatalf("expected 0 plays while disabled, got %d", fp.count())
	}

	svc.SetEnabled(true)
	if !svc.Enabled() {
		t.Fatal("expected enabled after SetEnabled(true)")
	}
	_ = svc.Play(EventPress)
	if fp.count() != 1 {
		t.Fatalf("expected 1 play, got %d", fp.count())
	}

	// Rapid repeat within deduplication window must be suppressed (max 1 per action).
	now = now.Add(10 * time.Millisecond)
	_ = svc.Play(EventPress)
	if fp.count() != 1 {
		t.Fatalf("rapid click within MinInterval should be deduped, got %d", fp.count())
	}

	// After MinInterval, next semantic event plays.
	now = now.Add(50 * time.Millisecond)
	_ = svc.Play(EventTick)
	if fp.count() != 2 || fp.events[1] != EventTick {
		t.Fatalf("expected EventTick after interval, got %+v", fp.events)
	}

	// Unknown event is ignored silently.
	now = now.Add(50 * time.Millisecond)
	_ = svc.Play(Event("bogus"))
	if fp.count() != 2 {
		t.Fatalf("unknown event must not play, got %d", fp.count())
	}

	// Turning off suppresses immediately.
	svc.SetEnabled(false)
	now = now.Add(50 * time.Millisecond)
	_ = svc.Play(EventPulse)
	if fp.count() != 2 {
		t.Fatalf("disabling must suppress immediately, got %d", fp.count())
	}

	// Audition works explicitly while open, then stops after Close.
	_ = svc.Audition(EventPress)
	if fp.count() != 3 {
		t.Fatalf("audition should emit 1 sound, got %d", fp.count())
	}

	if err := svc.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if svc.Enabled() {
		t.Fatal("service must report disabled after Close")
	}
	_ = svc.Play(EventPress)
	_ = svc.Audition(EventPress)
	if fp.count() != 3 || !fp.closed {
		t.Fatalf("no plays allowed after Close, count=%d closed=%v", fp.count(), fp.closed)
	}
}

func TestServiceDeviceErrorNonBlocking(t *testing.T) {
	fp := &fakePlayer{err: errors.New("no audio output device")}
	svc := New(fp, Options{Enabled: true})
	err := svc.Play(EventPress)
	if err == nil || svc.LastError() == nil {
		t.Fatal("expected device error to be recorded without panicking")
	}
}

func TestNativeSynthesisClipsNonEmpty(t *testing.T) {
	p := NewNativePlayer()
	p.initClips()
	for _, ev := range []Event{EventPress, EventTick, EventRelease, EventPage, EventPulse} {
		if p.clips[ev] == nil {
			t.Errorf("missing synthesized clip for %q", ev)
		}
	}
	_ = p.Close()
}
