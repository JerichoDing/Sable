package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/browser"
	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
)

type fakeDockBrowser struct {
	next       int
	scopes     []pi.NativeScope
	operations []string
	control    browser.ControlState
	closed     chan string
	url        string
	createErr  error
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
		f.url = args.URL
	}
	return protocol.BrowserResult{}, nil
}
func (f *fakeDockBrowser) NativeView(string) *mygo.WebView { return nil }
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
