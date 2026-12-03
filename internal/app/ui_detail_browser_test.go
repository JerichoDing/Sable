package app

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/theme"
)

func TestDetailBrowserTabsEscapeDraftAndNarrowLayout(t *testing.T) {
	for _, variant := range []struct{ inline, dark bool }{{true, false}, {true, true}, {false, false}, {false, true}} {
		a, ch := folderTestApp(t)
		fake := &fakeDockBrowser{closed: make(chan string, 8), url: "about:blank"}
		a.dockBrowserOverride = fake
		t.Cleanup(a.closeConversationDocks)
		width := 1400
		height := 800
		if !variant.inline {
			width = 700
			height = 580
		}
		tt := folderTester(a, ch, width, height, variant.inline)
		tt.SetDark(variant.dark)
		scheduleClick(t, tt, "会话详情")
		scheduleClick(t, tt, "打开会话浏览器")
		d := a.conversationDocks[ch]
		first := d.detailBrowserTab
		if a.currentDock() != nil || !ch.DetailBrowserVisible() || len(fake.scopes) != 1 || fake.scopes[0].SessionID != ch.SessionID() {
			t.Fatal("browser left its detail owner")
		}
		scheduleClick(t, tt, "面板浏览器地址")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("unfinished address")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if !ch.BotDetailsVisible() || !tt.Focused("打开会话浏览器") {
			t.Fatal("Escape closed details or lost origin focus")
		}
		scheduleClick(t, tt, "打开会话浏览器")
		if d.detailBrowserTab != first || first.browser.draft != "unfinished address" || fake.next != 1 {
			t.Fatal("tab switch recreated browser or lost address draft")
		}
		scheduleClick(t, tt, "新建浏览器标签")
		second := d.detailBrowserTab
		if first == second || !ch.DetailBrowserVisible() || a.currentDock() != nil || len(d.tabs) != 2 {
			t.Fatal("new tab escaped detail container")
		}
		scheduleClick(t, tt, fmt.Sprintf("详情浏览器标签 %d", first.id))
		if d.detailBrowserTab != first || navigationInputValue(t, tt, "面板浏览器地址") != "unfinished address" {
			t.Fatal("selecting tab lost its draft")
		}
		tt.Advance(theme.MotionSlow * 2)
		tt.Frame()
		panel := foundationRect(t, tt, "session-details-panel")
		for _, label := range []string{"关闭详情", "Bot 详情标签", "打开会话浏览器", "浏览器后退", "浏览器前进", "刷新浏览器", "面板浏览器地址", "新建浏览器标签", "接管浏览器", "停止浏览器操作"} {
			r := foundationRect(t, tt, label)
			r.X -= panel.X
			r.Y -= panel.Y
			foundationInside(t, r, panel.W, panel.H)
		}
		deepNavigationPreview(t, tt, fmt.Sprintf("detail-browser-inline-%v-dark-%v.png", variant.inline, variant.dark))
		scheduleClick(t, tt, fmt.Sprintf("关闭详情浏览器标签 %d", first.id))
		tt.Frame()
		if d.detailBrowserTab != second || !ch.DetailBrowserVisible() {
			t.Fatal("closing selected tab lost the sibling or container")
		}
		if !tt.Focused(fmt.Sprintf("详情浏览器标签 %d", second.id)) {
			t.Fatal("closing a tab lost keyboard focus")
		}
		scheduleClick(t, tt, fmt.Sprintf("关闭详情浏览器标签 %d", second.id))
		if !tt.HasText("当前没有浏览器标签") || !ch.DetailBrowserVisible() {
			t.Fatal("last tab closed parent details")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if !ch.BotDetailsVisible() {
			t.Fatal("empty browser did not return to details")
		}
	}
}

func TestDetailBrowserAddressIMEKeepsNavigationAndEscapeLocal(t *testing.T) {
	for _, inline := range []bool{false, true} {
		a, ch := folderTestApp(t)
		fake := &fakeDockBrowser{closed: make(chan string, 8), url: "about:blank"}
		a.dockBrowserOverride = fake
		t.Cleanup(a.closeConversationDocks)
		width := 700
		if inline {
			width = 1400
		}
		tt := folderTester(a, ch, width, 800, inline)
		scheduleClick(t, tt, "会话详情")
		scheduleClick(t, tt, "打开会话浏览器")
		scheduleClick(t, tt, "面板浏览器地址")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Compose("nihao", 5)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if len(fake.operations) != 0 {
			t.Fatal("IME confirmation navigated the browser")
		}
		tt.Compose("", 0)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("https://example.test/你好")
		tt.Compose("zhongwen", 8)
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if !ch.DetailBrowserVisible() {
			t.Fatal("IME Escape left the browser container")
		}
		tt.Compose("", 0)
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if !ch.BotDetailsVisible() || !tt.Focused("打开会话浏览器") {
			t.Fatal("Escape after composition lost the detail return path")
		}
		scheduleClick(t, tt, "打开会话浏览器")
		if got := navigationInputValue(t, tt, "面板浏览器地址"); got != "https://example.test/你好" {
			t.Fatalf("address composition replaced committed draft: %q", got)
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if fake.url != "https://example.test/你好" || len(fake.operations) != 1 {
			t.Fatal("normal Enter after composition no longer navigates")
		}
	}
}

func TestDetailBrowserPendingCloseRetryAndOwnerIsolation(t *testing.T) {
	a, ch := folderTestApp(t)
	fake := &fakeDockBrowser{closed: make(chan string, 8), url: "about:blank", createErr: errors.New("fixture unavailable")}
	a.dockBrowserOverride = fake
	t.Cleanup(a.closeConversationDocks)
	tt := folderTester(a, ch, 1400, 900, true)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "打开会话浏览器")
	if !tt.HasText("fixture unavailable") {
		t.Fatal("browser failure hidden")
	}
	var pending []func() func()
	a.workspaceIOLaunch = func(work func() func()) { pending = append(pending, work) }
	fake.createErr = nil
	scheduleClick(t, tt, "重试浏览器")
	if len(pending) != 1 {
		t.Fatal("missing retry")
	}
	id := a.conversationDocks[ch].detailBrowserTab.id
	scheduleClick(t, tt, fmt.Sprintf("关闭详情浏览器标签 %d", id))
	pending[0]()()
	tt.Frame()
	if len(a.conversationDocks[ch].tabs) != 0 || !tt.HasText("当前没有浏览器标签") {
		t.Fatal("late creation revived closed target")
	}
	select {
	case <-fake.closed:
	case <-time.After(time.Second):
		t.Fatal("late target leaked")
	}
	a.workspaceIOLaunch = func(work func() func()) { work()() }
	a.openTeamBot(a.teamUI.bots[1])
	second := a.chat
	a.chat, a.chats, a.split = ch, [2]*chat.Chat{ch, second}, true
	a.openDetailBrowser(second)
	if len(a.conversationDocks[ch].tabs) != 0 || a.conversationDocks[second].detailBrowserTab.browser.scope.SessionID == ch.SessionID() {
		t.Fatal("secondary browser borrowed primary ownership")
	}
	second.ClosePanel()
	if !ch.DetailBrowserVisible() || a.chat != ch || !a.split {
		t.Fatal("closing secondary affected primary details or split")
	}
}

func TestDetailBrowserActiveTabRevealedAndAdjacentAfterClose(t *testing.T) {
	a, ch := folderTestApp(t)
	f := &fakeDockBrowser{closed: make(chan string, 16), url: "about:blank"}
	a.dockBrowserOverride = f
	t.Cleanup(a.closeConversationDocks)
	tt := folderTester(a, ch, 700, 580, false)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "打开会话浏览器")
	for i := 0; i < 9; i++ {
		scheduleClick(t, tt, "新建浏览器标签")
	}
	d := a.conversationDocks[ch]
	check := func() {
		t.Helper()
		tt.Frame()
		tt.Frame()
		selected := d.detailBrowserTab
		strip := foundationRect(t, tt, "详情浏览器标签列表")
		primary := foundationRect(t, tt, fmt.Sprintf("详情浏览器标签 %d", selected.id))
		close := foundationRect(t, tt, fmt.Sprintf("关闭详情浏览器标签 %d", selected.id))
		if primary.X < strip.X-1 || close.X+close.W > strip.X+strip.W+1 || d.tabs[d.active] != selected {
			t.Fatalf("selected tab outside strip: tab %d select=%+v close=%+v strip=%+v", selected.id, primary, close, strip)
		}
	}
	check()
	tt.SetSize(375, 560)
	check()
	last := d.detailBrowserTab
	ch.BackFromDetailBrowser()
	tt.Frame()
	scheduleClick(t, tt, "打开会话浏览器")
	check()
	if d.detailBrowserTab != last || f.next != 10 {
		t.Fatal("reopening did not restore the selected native target")
	}
	previous := d.tabs[d.active-1]
	scheduleClick(t, tt, fmt.Sprintf("关闭详情浏览器标签 %d", last.id))
	check()
	if d.detailBrowserTab != previous || !tt.Focused(fmt.Sprintf("详情浏览器标签 %d", previous.id)) {
		t.Fatal("closing the last selected tab did not focus the adjacent page")
	}
}
