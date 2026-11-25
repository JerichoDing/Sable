package browser

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNativeURLRejectsExternalHandlersAndLocalFiles(t *testing.T) {
	for _, raw := range []string{"file:///etc/passwd", "javascript:alert(1)", "mailto:test@example.test", "chrome://settings", "ftp://example.test/", "https://user:secret@example.test/", "https://", "about:config"} {
		if nativeURL(raw) == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, raw := range []string{"about:blank", "http://127.0.0.1:1234/", "https://example.test/path?q=1#section"} {
		if err := nativeURL(raw); err != nil {
			t.Errorf("rejected %q: %v", raw, err)
		}
	}
}
func TestContainerCreationFailureHasNoFallback(t *testing.T) {
	want := errors.New("webview unavailable")
	calls := 0
	s := NewWithFactory(func(context.Context) (Engine, error) { calls++; return nil, want }, nil)
	defer s.Close()
	_, err := s.Browser(context.Background())
	if !errors.Is(err, want) || calls != 1 || s.Existing() != nil {
		t.Fatalf("unexpected fallback: %v, calls=%d", err, calls)
	}
}

func TestNativeConcurrentCloseDoesNotWaitForUIThread(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	tab := &NativeTab{b: &NativeEngine{}, ctx: ctx, cancel: cancel, done: make(chan struct{}), closeView: func() { close(entered); <-release }}
	go func() { _ = tab.Close(); close(finished) }()
	<-entered
	second := make(chan struct{})
	go func() { _ = tab.Close(); close(second) }()
	select {
	case <-second:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("UI close waited for native destruction on the UI thread")
	}
	if !tab.CachedMetadata().Closed || ctx.Err() == nil {
		t.Fatal("close did not invalidate operations before destruction")
	}
	select {
	case <-tab.Done():
	default:
		t.Fatal("close notification delayed until UI destruction")
	}
	close(release)
	<-finished
}
