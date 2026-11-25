package browser

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sable/internal/pi"
)

func TestQuietModeRetainedDraftAndReclaim(t *testing.T) {
	svc, eng := newTestService(t, nil)
	var presented []string
	svc.OnPresented = func(id string) { presented = append(presented, id) }
	scope := pi.NativeScope{SessionID: "quiet-session", ProjectRoot: t.TempDir()}

	// 1. Agent opens a quiet draft tab (present=false).
	d1, err := browserCall(svc, scope, "new_tab", Operation{URL: "https://example.com/1"})
	if err != nil {
		t.Fatal(err)
	}
	if d1.Tab.Retained || !d1.Tab.OpenedByAgent {
		t.Fatalf("expected draft agent tab, got %+v", d1.Tab)
	}
	if len(svc.RetainedTabs(scope.SessionID)) != 0 {
		t.Fatalf("draft tab leaked into RetainedTabs: %+v", svc.RetainedTabs(scope.SessionID))
	}
	if len(svc.DraftTabs(scope.SessionID)) != 1 {
		t.Fatalf("expected 1 draft tab, got %+v", svc.DraftTabs(scope.SessionID))
	}
	if len(presented) != 0 {
		t.Fatalf("quiet draft unexpectedly presented: %v", presented)
	}

	// 2. Agent opens a second draft tab -> agentTabID moves to d2; d1 is now reclaimable.
	d2, err := browserCall(svc, scope, "new_tab", Operation{URL: "https://example.com/2"})
	if err != nil {
		t.Fatal(err)
	}
	if d2.AgentTabID != d2.Tab.ID {
		t.Fatalf("agentTabId = %q, want %q", d2.AgentTabID, d2.Tab.ID)
	}

	// 3. Agent opens a third tab with present=true -> permanently retained and presented.
	p3, err := browserCall(svc, scope, "new_tab", Operation{URL: "https://example.com/3", Present: true})
	if err != nil {
		t.Fatal(err)
	}
	if !p3.Tab.Retained || !p3.Presented {
		t.Fatalf("present=true tab not retained: %+v", p3)
	}
	if len(presented) != 1 || presented[0] != p3.Tab.ID {
		t.Fatalf("OnPresented = %v, want [%s]", presented, p3.Tab.ID)
	}
	if got := svc.RetainedTabs(scope.SessionID); len(got) != 1 || got[0].ID != p3.Tab.ID {
		t.Fatalf("RetainedTabs = %+v, want only %s", got, p3.Tab.ID)
	}

	// 4. Mark d2 as in-flight while ReclaimDraftTabs runs: d1 closes, d2 survives, p3 survives.
	inFlightStarted := make(chan struct{})
	releaseInFlight := make(chan struct{})
	eng.mu.Lock()
	eng.onExec = func(tab *fakeTab, ctx context.Context, action string, args Operation) (Result, error) {
		if tab.ID() == d2.Tab.ID && action == "wait_for" {
			close(inFlightStarted)
			<-releaseInFlight
			meta := tab.CachedMetadata()
			return Result{Tab: &meta, Wait: &WaitResult{Matched: true}}, nil
		}
		meta := tab.CachedMetadata()
		return Result{Tab: &meta}, nil
	}
	eng.mu.Unlock()

	// Create d4 as another idle draft, leaving agentTabId = p3 (via select_tab).
	_, _ = browserCall(svc, scope, "select_tab", Operation{TabID: p3.Tab.ID})
	doneWait := make(chan error, 1)
	go func() {
		_, err := browserCall(svc, scope, "wait_for", Operation{TabID: d2.Tab.ID, Kind: "text", Value: "ready"})
		doneWait <- err
	}()
	<-inFlightStarted

	reclaimed := svc.ReclaimDraftTabs(scope.SessionID)
	if reclaimed != 1 {
		t.Fatalf("reclaimed = %d, want 1 (only idle draft d1)", reclaimed)
	}
	// Verify d1 is closed, d2 is still open (was in-flight), p3 is still open (retained).
	if !svc.PageState(d1.Tab.ID).Tab.Closed {
		t.Fatal("idle draft d1 was not closed on reclaim")
	}
	if svc.PageState(d2.Tab.ID).Tab.Closed {
		t.Fatal("in-flight draft d2 was closed during reclaim")
	}
	if svc.PageState(p3.Tab.ID).Tab.Closed {
		t.Fatal("retained tab p3 was closed during reclaim")
	}

	close(releaseInFlight)
	if err := <-doneWait; err != nil {
		t.Fatalf("in-flight wait failed: %v", err)
	}
	// Now d2 is idle and != agentTabID -> second reclaim closes d2.
	if n := svc.ReclaimDraftTabs(scope.SessionID); n != 1 {
		t.Fatalf("second reclaim = %d, want 1", n)
	}
	if !svc.PageState(d2.Tab.ID).Tab.Closed {
		t.Fatal("d2 not closed after in-flight finished")
	}
}

func TestMaxBrowserTabsLRUEvictionProtectsRetainedTabs(t *testing.T) {
	svc, _ := newTestService(t, nil)
	tick := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time {
		tick = tick.Add(time.Second)
		return tick
	}
	scope := pi.NativeScope{SessionID: "lru-tabs", ProjectRoot: t.TempDir()}

	// Create 3 retained tabs.
	var retainedIDs []string
	for i := 0; i < 3; i++ {
		r, err := browserCall(svc, scope, "new_tab", Operation{Present: true})
		if err != nil {
			t.Fatal(err)
		}
		retainedIDs = append(retainedIDs, r.Tab.ID)
	}

	// Open 25 quiet draft tabs (exceeding MaxBrowserTabs=20).
	var draftIDs []string
	for i := 0; i < 25; i++ {
		r, err := browserCall(svc, scope, "new_tab", Operation{})
		if err != nil {
			t.Fatal(err)
		}
		draftIDs = append(draftIDs, r.Tab.ID)
	}

	openTabs := svc.AllSessionTabs(scope.SessionID)
	if len(openTabs) > MaxBrowserTabs {
		t.Fatalf("open tabs = %d, exceeds MaxBrowserTabs=%d", len(openTabs), MaxBrowserTabs)
	}
	// All 3 retained tabs MUST survive.
	for _, id := range retainedIDs {
		if svc.PageState(id).Tab.Closed {
			t.Fatalf("retained tab %s was evicted by LRU", id)
		}
	}
	// Oldest draft tabs were evicted; newest draft (agentTabId) survives.
	if !svc.PageState(draftIDs[0]).Tab.Closed {
		t.Fatalf("oldest draft tab %s was not evicted", draftIDs[0])
	}
	if svc.PageState(draftIDs[len(draftIDs)-1]).Tab.Closed {
		t.Fatalf("newest agentTabId %s was evicted", draftIDs[len(draftIDs)-1])
	}
}

func TestMaxBackgroundSessionsLRUEviction(t *testing.T) {
	svc, _ := newTestService(t, nil)
	tick := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time {
		tick = tick.Add(time.Second)
		return tick
	}
	root := t.TempDir()

	// Mark foreground session with a draft tab.
	fgScope := pi.NativeScope{SessionID: "fg-session", ProjectRoot: root}
	fgTab, err := browserCall(svc, fgScope, "new_tab", Operation{})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetForegroundSession(fgScope.SessionID)

	// Create 12 background sessions (> MaxBackgroundSessions=8).
	var bgTabs []string
	for i := 0; i < 12; i++ {
		sc := pi.NativeScope{SessionID: fmt.Sprintf("bg-%02d", i), ProjectRoot: root, TriggeredBy: "automation"}
		r, err := browserCall(svc, sc, "new_tab", Operation{})
		if err != nil {
			t.Fatal(err)
		}
		bgTabs = append(bgTabs, r.Tab.ID)
	}

	// Foreground session must survive.
	if svc.PageState(fgTab.Tab.ID).Tab.Closed {
		t.Fatal("foreground session tab was evicted")
	}
	// Oldest background session (bg-00) should have been evicted.
	svc.mu.Lock()
	_, bg0Exists := svc.sessions["bg-00"]
	_, bg11Exists := svc.sessions["bg-11"]
	totalSessions := len(svc.sessions)
	svc.mu.Unlock()
	if bg0Exists {
		t.Fatal("oldest background session bg-00 was not evicted")
	}
	if !bg11Exists {
		t.Fatal("newest background session bg-11 was evicted")
	}
	// 1 foreground + 1 current + <= MaxBackgroundSessions (8)
	if totalSessions > MaxBackgroundSessions+2 {
		t.Fatalf("too many sessions retained: %d", totalSessions)
	}
}

func TestLocalDirectoryPreviewAndSamePathTabReuse(t *testing.T) {
	svc, _ := newTestService(t, nil)
	root := t.TempDir()
	siteDir := filepath.Join(root, "report-site")
	if err := os.MkdirAll(siteDir, 0700); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(siteDir, "index.html")
	if err := os.WriteFile(indexPath, []byte(`<!doctype html><title>Report</title><h1>v1</h1>`), 0600); err != nil {
		t.Fatal(err)
	}
	scope := pi.NativeScope{SessionID: "preview-reuse", ProjectRoot: root}

	// Open directory path directly -> resolves to index.html.
	first, err := browserCall(svc, scope, "preview_open", Operation{Path: "report-site", Present: true})
	if err != nil {
		t.Fatal(err)
	}
	if first.Reused || !first.Tab.Retained || first.Tab.LocalPreviewPath == "" {
		t.Fatalf("first preview_open unexpected: %+v", first)
	}

	// Open another distinct tab in between so active/agent tab moves away.
	other, err := browserCall(svc, scope, "new_tab", Operation{URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if other.Tab.ID == first.Tab.ID {
		t.Fatal("new_tab returned same id")
	}

	// Re-open the exact same directory via index.html file path -> MUST reuse first tab!
	second, err := browserCall(svc, scope, "preview_open", Operation{Path: filepath.Join("report-site", "index.html")})
	if err != nil {
		t.Fatal(err)
	}
	if !second.Reused || second.Tab.ID != first.Tab.ID {
		t.Fatalf("expected tab reuse of %s, got reused=%v id=%s", first.Tab.ID, second.Reused, second.Tab.ID)
	}
}

func TestPopupInheritsOpenerRetainedStatus(t *testing.T) {
	svc, _ := newTestService(t, nil)
	var presented []string
	svc.OnPresented = func(id string) { presented = append(presented, id) }
	scope := pi.NativeScope{SessionID: "popup-test", ProjectRoot: t.TempDir()}

	draft, err := browserCall(svc, scope, "new_tab", Operation{})
	if err != nil {
		t.Fatal(err)
	}
	svc.openPopup(draft.Tab.ID, "https://example.com/popup-quiet")
	if len(presented) != 0 {
		t.Fatalf("popup from quiet draft tab unexpectedly presented: %v", presented)
	}
	if len(svc.DraftTabs(scope.SessionID)) != 2 {
		t.Fatalf("expected 2 draft tabs after quiet popup, got %+v", svc.DraftTabs(scope.SessionID))
	}

	retained, err := browserCall(svc, scope, "new_tab", Operation{Present: true})
	if err != nil {
		t.Fatal(err)
	}
	svc.openPopup(retained.Tab.ID, "https://example.com/popup-retained")
	if len(svc.RetainedTabs(scope.SessionID)) != 2 {
		t.Fatalf("expected 2 retained tabs after retained popup, got %+v", svc.RetainedTabs(scope.SessionID))
	}
	if len(presented) != 2 {
		t.Fatalf("expected retained popup to invoke OnPresented, got %v", presented)
	}
}
