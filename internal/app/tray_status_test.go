package app

import (
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/assets"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

type fakeTraySink struct {
	mu         sync.Mutex
	dark       bool
	icons      [][]byte
	templates  []bool
	tooltips   []string
	onAppearFn func()
}

func (f *fakeTraySink) Dark() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dark
}

func (f *fakeTraySink) SetIcon(png []byte, template bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.icons = append(f.icons, png)
	f.templates = append(f.templates, template)
	return nil
}

func (f *fakeTraySink) SetToolTip(tip string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tooltips = append(f.tooltips, tip)
}

func (f *fakeTraySink) OnAppearanceChange(fn func()) func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onAppearFn = fn
	return func() {}
}

func (f *fakeTraySink) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.icons)
}

type fakeDockSink struct {
	mu    sync.Mutex
	icons [][]byte
}

func (d *fakeDockSink) SetIcon(png []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.icons = append(d.icons, png)
	return nil
}

func (d *fakeDockSink) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.icons)
}

func TestAppTrayStatusBadgesAndRotation(t *testing.T) {
	a := &App{nav: "chat", sidecarState: statusOnline}
	a.chat = chat.New("")
	a.chats[0] = a.chat

	sink := &fakeTraySink{dark: true}
	dock := &fakeDockSink{}
	a.initTrayStatus(sink, dock)
	defer a.closeTrayStatus()
	if dock.count() == 0 {
		t.Fatalf("expected initTrayStatus to set initial HIG DockIcon")
	}

	// 1. Online idle -> no badge dot (template=true).
	working, badge, _ := a.computeTrayState()
	if working || badge != assets.TrayBadgeNone {
		t.Fatalf("expected idle TrayBadgeNone, got working=%v badge=%v", working, badge)
	}

	// 2. Run finishes with succeeded -> green dot (TrayBadgeCompleted).
	a.runFinished(chat.RunCompletion{Outcome: "succeeded"})
	_, badge, _ = a.computeTrayState()
	if badge != assets.TrayBadgeCompleted {
		t.Fatalf("expected TrayBadgeCompleted after succeeded run, got %v", badge)
	}

	// 3. Clearing unread restores TrayBadgeNone.
	a.clearTrayUnread()
	_, badge, _ = a.computeTrayState()
	if badge != assets.TrayBadgeNone {
		t.Fatalf("expected TrayBadgeNone after clearTrayUnread, got %v", badge)
	}

	// 4. Run finishes with failed -> amber error dot (TrayBadgeError).
	a.runFinished(chat.RunCompletion{Outcome: "failed"})
	_, badge, _ = a.computeTrayState()
	if badge != assets.TrayBadgeError {
		t.Fatalf("expected TrayBadgeError after failed run, got %v", badge)
	}

	// 5. Pending secret request requires user action -> red dot (TrayBadgeAction, highest priority).
	a.teamUI.secretRequests = []team.SecretRequest{{ID: "req-1", Name: "API_KEY", State: "pending"}}
	_, badge, _ = a.computeTrayState()
	if badge != assets.TrayBadgeAction {
		t.Fatalf("expected TrayBadgeAction when user action required, got %v", badge)
	}
	a.teamUI.secretRequests = nil
	a.clearTrayUnread()

	// 6. Offline sidecar -> gray dot (TrayBadgeOffline).
	a.sidecarState = statusOffline
	_, badge, _ = a.computeTrayState()
	if badge != assets.TrayBadgeOffline {
		t.Fatalf("expected TrayBadgeOffline when sidecar offline, got %v", badge)
	}

	// 7. Working state drives continuous rotation frames on the tray icon.
	before := sink.count()
	a.trayStatus.update(true, assets.TrayBadgeNone, "Sable · Agent 运行中")
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && sink.count() < before+2 {
		time.Sleep(15 * time.Millisecond)
	}
	a.trayStatus.update(false, assets.TrayBadgeNone, "Sable")
	if sink.count() < before+2 {
		t.Fatalf("expected tray rotation ticker to advance icon frames while working, count=%d (before=%d)", sink.count(), before)
	}

	// 8. Clicking the top-right status bar icon triggers a 120° rotation pulse even while idle.
	beforePulse := sink.count()
	a.triggerTrayClickPulse()
	deadline = time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && sink.count() < beforePulse+4 {
		time.Sleep(15 * time.Millisecond)
	}
	if sink.count() < beforePulse+4 {
		t.Fatalf("expected tray click pulse to rotate status bar icon frames, count=%d (before=%d)", sink.count(), beforePulse)
	}

	// 9. Clicking the macOS Dock icon triggers the Dock click pulse frame sequence.
	beforeDock := dock.count()
	a.triggerDockClickPulse()
	// Dock 帧在首次点击时懒生成（PNG 解码 + 光栅化），-race 下可能超过 500ms。
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && dock.count() < beforeDock+3 {
		time.Sleep(15 * time.Millisecond)
	}
	if dock.count() < beforeDock+3 {
		t.Fatalf("expected dock click pulse to animate Dock icon frames, count=%d (before=%d)", dock.count(), beforeDock)
	}
}

func TestSableBrandViewsInAboutAndWelcome(t *testing.T) {
	a := &App{
		nav:          "chat",
		sidecarState: statusOnline,
		settingsOpen: true,
		settingsTab:  "about",
	}
	a.chat = chat.New("")
	a.chats[0] = a.chat

	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		a.view(c)
	}, 1080, 720)
	tt.Frame()

	if !tt.HasText("Sable") {
		t.Fatalf("expected Sable brand title in settings about view, texts=%v", tt.Texts())
	}
	if err := tt.Click("Sable 品牌标志"); err != nil {
		t.Fatalf("click Sable brand vortex in about tab: %v", err)
	}
	tt.Advance(100 * time.Millisecond)
}

// darkCountingSink counts native appearance queries. mygo's Tray.Dark blocks on
// the main loop when called off the main thread, so the rotation goroutine must
// never call it (regression: spinner held c.mu while waiting for main → UI hang).
type darkCountingSink struct {
	fakeTraySink
	darkCalls int
}

func (s *darkCountingSink) Dark() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.darkCalls++
	return s.dark
}

func TestTrayRotationNeverQueriesAppearanceOffMain(t *testing.T) {
	var c trayStatusController
	sink := &darkCountingSink{}
	c.attach(sink, nil, nil)
	c.update(true, assets.TrayBadgeNone, "working")
	defer c.close()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && sink.count() < 4 {
		time.Sleep(10 * time.Millisecond)
	}
	if sink.count() < 4 {
		t.Fatalf("rotation did not advance, icons=%d", sink.count())
	}
	// Per-frame updates on the main thread reuse the cached appearance too.
	for i := 0; i < 5; i++ {
		c.update(true, assets.TrayBadgeNone, "working")
	}
	sink.mu.Lock()
	calls := sink.darkCalls
	appear := sink.onAppearFn
	sink.mu.Unlock()
	if calls != 1 {
		t.Fatalf("Dark() called %d times; want exactly 1 (cached after attach)", calls)
	}

	// An appearance change invalidates the cache: next update re-queries once.
	appear()
	c.update(true, assets.TrayBadgeNone, "working")
	sink.mu.Lock()
	calls = sink.darkCalls
	sink.mu.Unlock()
	if calls != 2 {
		t.Fatalf("after appearance change Dark() calls = %d; want 2", calls)
	}
}

type traySubscriptionProbe struct {
	fakeTraySink
	onRegister, onRemove func()
}

func (p *traySubscriptionProbe) OnAppearanceChange(fn func()) func() {
	p.onAppearFn = fn
	if p.onRegister != nil {
		p.onRegister()
	}
	return p.onRemove
}

func TestTrayNativeUnsubscribeRunsOutsideControllerLock(t *testing.T) {
	var c trayStatusController
	unlocked := func() {
		t.Helper()
		if !c.mu.TryLock() {
			t.Fatal("native callback was invoked with controller locked")
		}
		c.mu.Unlock()
	}
	removed, staleCalls := 0, 0
	off := func() { unlocked(); removed++ }
	old := &traySubscriptionProbe{onRegister: unlocked, onRemove: off}
	c.attach(old, nil, func() { staleCalls++ })
	newSink := &traySubscriptionProbe{onRegister: unlocked, onRemove: off}
	c.attach(newSink, nil, nil)
	old.onAppearFn()
	if removed != 1 || staleCalls != 0 {
		t.Fatal("replaced appearance subscription is still active")
	}
	c.close()
	if removed != 2 {
		t.Fatal("close did not unsubscribe the current native appearance listener")
	}

	// Native registration can itself reenter the controller before returning off.
	c.attach(&traySubscriptionProbe{onRegister: c.close, onRemove: off}, nil, nil)
	if removed != 3 || c.offAppear != nil {
		t.Fatal("late registration was installed on a closed controller")
	}
}

func TestTrayManagedAggregationAllocations(t *testing.T) {
	a := &App{sessionManager: chat.NewManager(nil, nil, nil)}
	t.Cleanup(a.sessionManager.Close)
	root := t.TempDir()
	for range 64 {
		a.sessionManager.Open(root, "", nil)
	}
	if got := testing.AllocsPerRun(100, func() { a.computeTrayState() }); got != 0 {
		t.Fatalf("aggregating 64 open conversations allocated %g times per frame", got)
	}
}

func TestTrayManagedRunsClearOnlyTransientCompletion(t *testing.T) {
	a := &App{sessionManager: chat.NewManager(nil, nil, nil), sidecarState: statusOffline, trayCompletedUnread: true}
	t.Cleanup(a.sessionManager.Close)
	working, badge, _ := a.computeTrayState()
	if working || badge != assets.TrayBadgeCompleted || !a.trayCompletedUnread {
		t.Fatal("idle/offline cleared an unacknowledged completion")
	}

	setRun := func(id, state string) {
		t.Helper()
		binding := team.Context{ID: id, Team: "t", Bot: "worker", SessionID: id, Kind: "direct", ProjectRoot: "/unused"}
		_, err := a.sessionManager.OpenTeam(binding, "worker", team.Run{ID: id, Team: "t", Context: id, State: state})
		if err != nil {
			t.Fatal(err)
		}
	}
	setRun("first", "running")
	working, badge, tip := a.computeTrayState()
	if !working || a.trayCompletedUnread || badge != assets.TrayBadgeNone || tip != "Sable · Agent 运行中" {
		t.Fatalf("hidden running context did not supersede transient completion: %v %v %q", working, badge, tip)
	}
	setRun("first", "succeeded") // finishes unseen; this chat now has its own unread completion
	setRun("second", "running")
	working, badge, tip = a.computeTrayState()
	if !working || badge != assets.TrayBadgeCompleted || tip != "Sable · 任务已完成" {
		t.Fatalf("lost other chat's unread completion: %v %v %q", working, badge, tip)
	}
	a.trayFailedUnread = true
	setRun("reconcile", "interrupted")
	working, badge, tip = a.computeTrayState()
	if !working || !a.trayFailedUnread || badge != assets.TrayBadgeAction || tip != "Sable · 需要用户操作" {
		t.Fatalf("pending reconciliation must outrank (not clear) failure: %v %v %q", working, badge, tip)
	}
}
