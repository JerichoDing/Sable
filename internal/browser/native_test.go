package browser

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestNativeURLRejectsExternalHandlersAndLocalFiles(t *testing.T) {
	for _, raw := range []string{
		"file:///etc/passwd",
		"javascript:alert(1)",
		"mailto:test@example.test",
		"chrome://settings",
		"ftp://example.test/",
		"https://user:secret@example.test/",
		"https://",
		"about:config",
	} {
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
	tab := &NativeTab{
		b:         &NativeEngine{},
		ctx:       ctx,
		cancel:    cancel,
		done:      make(chan struct{}),
		closeView: func() { close(entered); <-release },
	}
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

func TestNativeEngineFocusProtectionWindow(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	eng := NewNativeEngine(nil, nil)
	eng.now = func() time.Time { return now }

	if eng.ShouldProtectUIFocus() {
		t.Fatal("should not protect focus when UI does not own focus")
	}
	eng.SetUIOwnsFocus(true)
	eng.armFocusGuard()
	if !eng.ShouldProtectUIFocus() {
		t.Fatal("expected focus protection inside 250ms window")
	}
	now = now.Add(300 * time.Millisecond)
	if eng.ShouldProtectUIFocus() {
		t.Fatal("focus protection did not expire after 250ms")
	}
}

func TestNativeEngineDownloadCallbacksValidateAndTrace(t *testing.T) {
	dlDir := t.TempDir()
	eng := NewNativeEngine(nil, nil)
	eng.SetDownloadDir(dlDir)

	var records []DownloadRecord
	eng.SetDownloadHandler(func(r DownloadRecord) { records = append(records, r) })

	// Unsafe URL must be blocked and prevented.
	blockedEvt := &mygo.DownloadEvent{URL: "javascript:alert(1)", SuggestedName: "evil.js"}
	eng.handleWillDownload("tab-1", blockedEvt)
	if !blockedEvt.DefaultPrevented() {
		t.Fatal("unsafe download URL was not prevented")
	}
	if len(records) != 1 || records[0].Status != "blocked" {
		t.Fatalf("expected blocked download record, got %+v", records)
	}

	// Safe HTTP(S) download assigns sanitized collision-free path inside dlDir.
	safeEvt := &mygo.DownloadEvent{URL: "https://example.com/files/report.pdf", SuggestedName: "../report.pdf"}
	eng.handleWillDownload("tab-1", safeEvt)
	if safeEvt.DefaultPrevented() {
		t.Fatal("safe download was unexpectedly prevented")
	}
	if filepath.Dir(safeEvt.Path) != filepath.Clean(dlDir) || filepath.Base(safeEvt.Path) != "report.pdf" {
		t.Fatalf("unexpected download target path: %q", safeEvt.Path)
	}

	// OnDownloadDone records completion and failure.
	eng.handleDownloadDone("tab-1", &mygo.Download{URL: safeEvt.URL, Path: safeEvt.Path})
	eng.handleDownloadDone("tab-1", &mygo.Download{URL: safeEvt.URL, Path: safeEvt.Path, Err: errors.New("network reset")})
	if len(records) != 4 || records[2].Status != "completed" || records[3].Status != "failed" {
		t.Fatalf("unexpected download lifecycle records: %+v", records)
	}
}

func TestTruncateScriptResult(t *testing.T) {
	small, truncated := truncateScriptResult(map[string]string{"ok": "yes"})
	if truncated || small == nil {
		t.Fatalf("small result unexpectedly truncated: %v %v", small, truncated)
	}
	huge := strings.Repeat("a", MaxScriptResultJSON+500)
	got, truncated := truncateScriptResult(huge)
	if !truncated {
		t.Fatal("huge script result was not truncated")
	}
	if s, ok := got.(string); !ok || len(s) != MaxScriptResultJSON {
		t.Fatalf("truncated result length = %d, want %d", len(s), MaxScriptResultJSON)
	}
}
