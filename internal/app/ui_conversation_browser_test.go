package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"sable/internal/browser"
	"sable/internal/pi"
	"sable/internal/protocol"
)

type fakeDockBrowser struct {
	next       int
	scopes     []pi.NativeScope
	operations []string
	control    browser.ControlState
	closed     chan string
	url        string
	createErr  error
	view       *mygo.WebView
}

func (f *fakeDockBrowser) TabOwner(id string) string {
	for i, scope := range f.scopes {
		if id == fmt.Sprintf("b%d", i+1) {
			return scope.SessionID
		}
	}
	return ""
}

func (f *fakeDockBrowser) NewUserTab(_ context.Context, s pi.NativeScope) (protocol.BrowserResult, error) {
	f.scopes = append(f.scopes, s)
	if f.createErr != nil {
		return protocol.BrowserResult{}, f.createErr
	}
	f.next++
	return protocol.BrowserResult{Tab: &protocol.BrowserTab{ID: fmt.Sprintf("b%d", f.next), URL: "about:blank"}}, nil
}
func (f *fakeDockBrowser) UserOperation(_ context.Context, id, action string, args protocol.BrowserOperation) (protocol.BrowserResult, error) {
	if action == "close" {
		f.closed <- id
		return protocol.BrowserResult{}, nil
	}
	f.operations = append(f.operations, id+":"+action)
	if action == "navigate" {
		target, err := browser.NormalizeNavigationTarget(args.URL)
		if err != nil {
			return protocol.BrowserResult{}, err
		}
		f.url = target.PrimaryURL
	}
	return protocol.BrowserResult{}, nil
}
func (f *fakeDockBrowser) NativeView(string) *mygo.WebView { return f.view }
func (f *fakeDockBrowser) PageState(id string) browser.PageState {
	return browser.PageState{Tab: protocol.BrowserTab{ID: id, URL: f.url, Title: "Fixture"}, CanBack: true}
}
func (f *fakeDockBrowser) Control(string) browser.ControlState { return f.control }
func (f *fakeDockBrowser) SetUserControl(_ string, on bool) error {
	f.control = browser.ControlState{UserControl: on}
	return nil
}

func TestConversationBrowserNavigationTakeoverDraftAndLifecycle(t *testing.T) {
	a := dockTestApp(t)
	f := &fakeDockBrowser{closed: make(chan string, 8), url: "about:blank"}
	a.dockBrowserOverride = f
	tt := ui.NewTester(a.view, 1320, 860)
	openDockFromDetails(t, tt, "浏览器")
	d := a.currentDock()
	tab := d.tabs[d.active]
	p := tab.browser
	if a.nav != "chat" || p.id != "b1" || f.scopes[0].ProjectRoot != a.projectRoot {
		t.Fatal("browser left chat or lost originating workspace")
	}
	dockClick(t, tt, "面板浏览器地址")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("example.test/path")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if f.url != "https://example.test/path" || !f.control.UserControl {
		t.Fatalf("navigation/control mismatch: %q %+v", f.url, f.control)
	}
	p.refresh(tab)
	tt.Frame()
	dockClick(t, tt, "面板浏览器地址")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("unfinished draft")
	f.url = "https://redirect.test/"
	p.refresh(tab)
	tt.Frame()
	if p.draft != "unfinished draft" {
		t.Fatal("background URL refresh overwrote address draft")
	}
	dockClick(t, tt, "交还浏览器控制")
	if f.control.UserControl {
		t.Fatal("return control did not reach host")
	}
	dockClick(t, tt, "接管浏览器")
	if !f.control.UserControl {
		t.Fatal("takeover did not reach native host")
	}
	dockClick(t, tt, "收起工作面板")
	select {
	case <-f.closed:
		t.Fatal("collapse closed page")
	default:
	}
	openDockFromDetails(t, tt, "文件树")
	dockClick(t, tt, "面板标签 Fixture")
	if d.tabs[d.active] != tab || p.draft != "unfinished draft" {
		t.Fatal("switching tools discarded browser state")
	}
	dockClick(t, tt, "关闭面板标签 Fixture")
	select {
	case id := <-f.closed:
		if id != "b1" {
			t.Fatal("closed another page")
		}
	case <-time.After(time.Second):
		t.Fatal("browser target leaked")
	}
}

func TestConversationBrowserPendingCloseAndRetry(t *testing.T) {
	a := dockTestApp(t)
	f := &fakeDockBrowser{closed: make(chan string, 8), createErr: errors.New("no browser")}
	a.dockBrowserOverride = f
	tt := ui.NewTester(a.view, 1320, 860)
	openDockFromDetails(t, tt, "浏览器")
	if !tt.HasText("no browser") {
		t.Fatal("creation failure hidden")
	}
	f.createErr = nil
	var pending func() func()
	a.workspaceIOLaunch = func(work func() func()) { pending = work }
	dockClick(t, tt, "重试浏览器")
	dockClick(t, tt, "关闭面板标签 Fixture")
	pending()()
	if a.currentDock() != nil {
		t.Fatal("late creation resurrected closed pane")
	}
	select {
	case <-f.closed:
	case <-time.After(time.Second):
		t.Fatal("late target was not closed")
	}
}

func TestSettingsBrowserDelayedCreationKeepsFirstNavigation(t *testing.T) {
	a := dockTestApp(t)
	f := &fakeDockBrowser{closed: make(chan string, 8), url: "about:blank", createErr: errors.New("暂时无法启动")}
	a.dockBrowserOverride = f
	var jobs []func() func()
	a.workspaceIOLaunch = func(work func() func()) { jobs = append(jobs, work) }
	runNext := func() {
		t.Helper()
		if len(jobs) != 1 {
			t.Fatalf("expected one pending operation, got %d", len(jobs))
		}
		work := jobs[0]
		jobs = nil
		work()()
	}
	a.browserOpenURL("localhost:8080/docs")
	d := a.currentDock()
	tab := d.tabs[d.active]
	runNext()
	if tab.browser.err == "" || len(jobs) != 0 {
		t.Fatal("creation failure lost or attempted to navigate without a target")
	}
	tt := ui.NewTester(a.view, 1320, 860)
	f.createErr = nil
	dockClick(t, tt, "重试浏览器")
	runNext()
	runNext()
	tt.Frame()
	if f.url != "http://localhost:8080/docs" || len(f.operations) != 1 || tab.browser.draft != f.url {
		t.Fatalf("retry did not commit the original target exactly once: %+v, draft=%q", f.operations, tab.browser.draft)
	}
	a.browserOpenURL("closed.test")
	d.closeTab(d.active)
	runNext()
	if len(jobs) != 0 || len(f.operations) != 1 {
		t.Fatal("closed tab still attempted its first navigation")
	}
	select {
	case id := <-f.closed:
		if id != "b2" {
			t.Fatal("late creation closed the wrong native target")
		}
	case <-time.After(time.Second):
		t.Fatal("late native target leaked")
	}
}

func TestBrowserAddressSearchRedirectDraftAndExternalHandoff(t *testing.T) {
	a := dockTestApp(t)
	f := &fakeDockBrowser{closed: make(chan string, 8), url: "about:blank"}
	a.dockBrowserOverride = f
	tt := ui.NewTester(a.view, 1320, 860)
	openDockFromDetails(t, tt, "浏览器")
	tab := a.currentDock().tabs[0]
	dockClick(t, tt, "输入地址")
	if !tt.Focused("面板浏览器地址") || tab.browser.draft != "" {
		t.Fatalf("new tab did not focus an empty address, draft=%q", tab.browser.draft)
	}
	tt.Type("原生 控件")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if f.url != "https://www.google.com/search?q=%E5%8E%9F%E7%94%9F+%E6%8E%A7%E4%BB%B6" || tab.browser.draft != f.url {
		t.Fatalf("search did not commit: %q, draft=%q", f.url, tab.browser.draft)
	}
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Frame()
	tt.Type("localhost:4000")
	var pending func() func()
	a.workspaceIOLaunch = func(work func() func()) { pending = work }
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if pending == nil {
		t.Fatal("local address submission did not start")
	}
	tt.Key(ui.Ctrl, ui.KeyL)
	tt.Frame()
	tt.Type("下一次搜索")
	pending()()
	f.url = "https://redirect.test/ready"
	tt.Frame()
	if tab.browser.draft != "下一次搜索" {
		t.Fatalf("late navigation replaced the edited draft: %q", tab.browser.draft)
	}
	const external = "用默认浏览器打开当前网页"
	dockClick(t, tt, external)
	if got := tt.OpenedURLs(); len(got) != 1 || got[0] != f.url || tab.browser.draft != "下一次搜索" {
		t.Fatalf("external handoff opened %v with draft %q", got, tab.browser.draft)
	}
	tt.FailOpenURL(errors.New("没有可用程序"))
	dockClick(t, tt, external)
	tt.Frame()
	if !tt.HasText("无法打开默认浏览器：没有可用程序") {
		t.Fatal("default browser failure was hidden")
	}
	f.url = "about:blank"
	tt.Frame()
	count := len(tt.OpenedURLs())
	_ = tt.Click(external)
	tt.Frame()
	if len(tt.OpenedURLs()) != count {
		t.Fatal("blank tab opened an external browser")
	}
}

func TestExternalBrowserHandoffRequiresCommittedWebPage(t *testing.T) {
	for _, state := range []browser.PageState{
		{Tab: protocol.BrowserTab{URL: "file:///tmp/notes"}},
		{Tab: protocol.BrowserTab{URL: "https://user:password@example.test"}},
		{Tab: protocol.BrowserTab{URL: "http://localhost:8000"}, LocalPreviewPath: "/notes"},
		{Tab: protocol.BrowserTab{URL: "https://example.test"}, Loading: true},
		{Tab: protocol.BrowserTab{URL: "https://example.test", Closed: true}},
	} {
		if got := externalBrowserAddress(state); got != "" {
			t.Fatalf("unavailable page offered external handoff: %q", got)
		}
	}
}

func TestBrowserPresentationKeepsSettingsAndOtherConversation(t *testing.T) {
	a := dockTestApp(t)
	f := &fakeDockBrowser{closed: make(chan string, 8), url: "about:blank"}
	a.dockBrowserOverride = f
	owner := a.chat
	a.openConversationDock(owner, "browser")
	d := a.conversationDocks[owner]
	d.open = false
	a.settingsOpen = true
	a.nav = "project"
	a.presentNativeBrowser("b1")
	if !a.settingsOpen || a.nav != "project" || len(d.tabs) != 1 || !d.open {
		t.Fatal("late presentation dismissed settings or duplicated the native tab")
	}
	other := a.newChat()
	a.chat, a.chats[1], a.nav, a.settingsOpen = other, owner, "chat", false
	a.openConversationDock(other, "start")
	active := a.currentDock()
	a.presentNativeBrowser("b1")
	if a.dockOwner != other || a.currentDock() != active || d.tabs[d.active].browser.id != "b1" {
		t.Fatal("background tab displaced the visible conversation")
	}
}

func TestBrowserInitialLayoutWaitsForEachPageBeforeNavigation(t *testing.T) {
	a := &App{}
	views := []*mygo.WebView{{}, {}}
	ready := []chan struct{}{make(chan struct{}), make(chan struct{})}
	checkFirstBuild := false
	tt := ui.NewTester(func(c *ui.Context) {
		a.layoutInitialBrowserViews(c)
		if checkFirstBuild {
			checkFirstBuild = false
			for _, signal := range ready {
				select {
				case <-signal:
					t.Fatal("released navigation before the first layout completed")
				default:
				}
			}
		}
	}, 1180, 780)
	a.initialBrowserViews = map[*mygo.WebView]chan struct{}{views[0]: ready[0], views[1]: ready[1]}
	checkFirstBuild = true
	tt.Frame()
	for _, signal := range ready {
		select {
		case <-signal:
		default:
			t.Fatal("native page was not released after layout")
		}
	}
	if len(a.initialBrowserViews) != 0 {
		t.Fatal("initial slots retained after sizing")
	}
}

func TestBrowserReadOnlyPageKeepsContrastAndTakesOverOnClick(t *testing.T) {
	a := dockTestApp(t)
	host := &fakeDockBrowser{view: &mygo.WebView{}, closed: make(chan string, 2), url: "https://fixture.test"}
	a.dockBrowserOverride = host
	tt := ui.NewTester(a.view, 1320, 860)
	openDockFromDetails(t, tt, "浏览器")
	r := foundationRect(t, tt, "点击接管网页")
	x, y := int(r.X+r.W/2), int(r.Y+r.H/2)
	locked := tt.Image().At(x, y)
	if host.control.UserControl {
		t.Fatal("page was interactive before takeover")
	}
	dockClick(t, tt, "点击接管网页")
	if !host.control.UserControl {
		t.Fatal("click did not transfer page control")
	}
	if _, ok := tt.Find("点击接管网页"); ok {
		t.Fatal("takeover cover still intercepts page input")
	}
	if live := tt.Image().At(x, y); locked != live {
		t.Fatalf("viewing an agent page changed its opacity: locked=%v live=%v", locked, live)
	}
}
