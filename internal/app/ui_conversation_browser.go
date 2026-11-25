package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/browser"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

type dockBrowserHost interface {
	NewUserTab(context.Context, pi.NativeScope) (protocol.BrowserResult, error)
	UserOperation(context.Context, string, string, protocol.BrowserOperation) (protocol.BrowserResult, error)
	NativeView(string) *mygo.WebView
	PageState(string) browser.PageState
	Control(string) browser.ControlState
	SetUserControl(string, bool) error
}
type dockBrowserPage struct {
	host                   dockBrowserHost
	id, draft, source, err string
	scope                  pi.NativeScope
	busy, closed           bool
	addressComposing       bool
	retryFocus             bool
	ctx                    context.Context
	cancel, opCancel       context.CancelFunc
	queue                  []func(context.Context) error
}

func (a *App) startDockBrowser(tab *conversationDockTab, scope pi.NativeScope) {
	host := a.dockBrowserOverride
	if host == nil {
		host = a.browserHost()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &dockBrowserPage{host: host, ctx: ctx, cancel: cancel, busy: true, draft: "about:blank", source: "about:blank", scope: scope}
	tab.browser = p
	a.launchWorkspaceIO(func() func() {
		ctx, stop := context.WithTimeout(ctx, 30*time.Second)
		defer stop()
		r, err := host.NewUserTab(ctx, scope)
		return func() {
			if r.Tab != nil {
				p.id = r.Tab.ID
			}
			if p.closed {
				p.closeTarget()
				return
			}
			p.busy = false
			if err != nil {
				p.err = err.Error()
			}
			a.invalidate()
		}
	})
}
func (p *dockBrowserPage) closeTarget() {
	if p.id == "" {
		return
	}
	id := p.id
	p.id = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = p.host.UserOperation(ctx, id, "close", protocol.BrowserOperation{})
	}()
}
func (p *dockBrowserPage) close() {
	p.closed = true
	p.cancel()
	p.queue = nil
	p.closeTarget()
}

// The native view owns rendering, hit testing, selection, scrolling and IME.
// Metadata notifications invalidate the UI; no screenshots or polling are used.
func (p *dockBrowserPage) refresh(tab *conversationDockTab) browser.PageState {
	state := p.host.PageState(p.id)
	if state.Tab.URL != "" && state.Tab.URL != p.source {
		if p.draft == p.source {
			p.draft = state.Tab.URL
		}
		p.source = state.Tab.URL
	}
	if state.Tab.Title != "" {
		tab.title = state.Tab.Title
	} else if state.Tab.URL != "" {
		tab.title = state.Tab.URL
	}
	return state
}
func (a *App) enqueueDockBrowser(tab *conversationDockTab, work func(context.Context) error) {
	p := tab.browser
	if p.closed || p.id == "" {
		return
	}
	if len(p.queue) >= 128 {
		p.err = "浏览器暂时繁忙，请稍后再试"
		return
	}
	p.queue = append(p.queue, work)
	a.runDockBrowserQueue(tab)
}
func (a *App) runDockBrowserQueue(tab *conversationDockTab) {
	p := tab.browser
	if p.closed || p.busy || len(p.queue) == 0 {
		return
	}
	work := p.queue[0]
	p.queue = p.queue[1:]
	p.busy, p.err = true, ""
	ctx, cancel := context.WithTimeout(p.ctx, 30*time.Second)
	p.opCancel = cancel
	a.launchWorkspaceIO(func() func() {
		err := work(ctx)
		cancel()
		return func() {
			p.busy, p.opCancel = false, nil
			if p.closed {
				return
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				p.err = err.Error()
			}
			a.runDockBrowserQueue(tab)
			a.invalidate()
		}
	})
}
func (a *App) dockBrowserAction(tab *conversationDockTab, action, url string) {
	p := tab.browser
	id := p.id
	a.enqueueDockBrowser(tab, func(ctx context.Context) error {
		if err := p.host.SetUserControl(id, true); err != nil {
			return err
		}
		_, err := p.host.UserOperation(ctx, id, action, protocol.BrowserOperation{URL: url})
		return err
	})
}
func browserAddress(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw != "" && raw != "about:blank" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	return raw
}

// State matrix: toolbar buttons have shared hover/press/native focus feedback;
// history and pending creation disable unavailable actions. Address edits survive
// background metadata refresh. Page input is enabled only after user takeover.
func (a *App) conversationBrowserView(c *ui.Context, tab *conversationDockTab) {
	a.conversationBrowserViewWithNew(c, tab, func() { a.openConversationDock(a.dockOwner, "browser") })
}

func (a *App) conversationBrowserViewWithNew(c *ui.Context, tab *conversationDockTab, newTab func()) {
	root := ui.Column(c.Key("browser-content")).Fill().MinHeight(0).Focusable().Label("浏览器操作区")
	root.Children(func() { a.conversationBrowserContent(c, tab, newTab, root) })
}

func (a *App) conversationBrowserContent(c *ui.Context, tab *conversationDockTab, newTab func(), root ui.Element) {
	p := tab.browser
	state := p.refresh(tab)
	control := p.host.Control(p.id)
	windowActive := a.win == nil || a.win.IsFocused()
	ui.Row(c).FillWidth().Padding(theme.Space2, theme.Space3).Gap(theme.Space2).AlignItems(ui.Center).Background(a.pal.Surface).Children(func() {
		status := "浏览器已就绪"
		if p.id == "" && p.busy {
			status = "正在启动浏览器…"
		} else if p.id == "" {
			status = "浏览器启动失败"
		} else if p.busy {
			status = "正在处理浏览器操作…"
		} else if control.UserControl {
			status = "你正在控制浏览器"
		} else if control.AgentRunning {
			status = "Agent 正在使用浏览器"
		}
		ui.Text(c, status).FontSize(theme.FontSecondary).TextColor(a.pal.Muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip("浏览器登录状态由应用共享，页面操作按会话区分。")
		label := "接管浏览器"
		if control.UserControl {
			label = "交还浏览器控制"
		}
		a.namedGhostButton(c, label, map[bool]string{false: "接管", true: "交还"}[control.UserControl], p.id == "" || p.busy, func() {
			if err := p.host.SetUserControl(p.id, !control.UserControl); err != nil {
				p.err = err.Error()
			}
		})
		a.namedGhostButton(c, "停止浏览器操作", "停止", p.id == "", func() {
			p.queue = nil
			if p.opCancel != nil {
				p.opCancel()
			}
			if err := p.host.SetUserControl(p.id, true); err != nil {
				p.err = err.Error()
			}
			a.dockBrowserAction(tab, "stop", "")
		})
	})
	ui.Row(c).FillWidth().Shrink(0).Padding(theme.Space2, theme.Space3).Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
		for _, item := range []struct {
			action, label string
			icon          *ui.SVG
			disabled      bool
		}{
			{"back", "浏览器后退", icons.ChevronLeft, !state.CanBack}, {"forward", "浏览器前进", icons.ChevronRight, !state.CanForward}, {"reload", "刷新浏览器", icons.Refresh, false},
		} {
			if a.iconButton(c.Key(item.action), item.icon, theme.IconSmall, a.pal.Text, item.label).Disabled(p.id == "" || p.busy || item.disabled).Clicked() {
				a.dockBrowserAction(tab, item.action, "")
			}
		}
		ui.Spacer(c)
		if a.iconButton(c, icons.Plus, theme.IconSmall, a.pal.Text, "新建浏览器标签").Clicked() {
			newTab()
		}
	})
	ui.Row(c).FillWidth().Shrink(0).Padding(theme.Space1, theme.Space3, theme.Space2, theme.Space3).Children(func() {
		wasComposing := p.addressComposing
		input := ui.TextInput(c, &p.draft).FillWidth().MinWidth(0).Radius(theme.RadiusPill).Placeholder("输入网址").Label("面板浏览器地址").Disabled(p.id == "" || p.closed)
		if p.id != "" {
			p.restoreRetryFocus(root, input, windowActive)
		}
		p.addressComposing = input.Composing()
		protectIMEEscape(input)
		// The Enter that finishes a composition must not also navigate. Keep
		// the prior frame's state because TextInput processes the commit first.
		if input.Submitted() && !wasComposing && !p.addressComposing && strings.TrimSpace(p.draft) != "" {
			a.dockBrowserAction(tab, "navigate", browserAddress(p.draft))
		}
	})
	errorText := p.err
	if errorText == "" {
		errorText = state.Error
	}
	if errorText != "" {
		ui.Column(c).FillWidth().Shrink(0).PaddingX(theme.Space3).Children(func() {
			a.settingsError(c, "浏览器错误", errorText)
		})
	}
	if p.id == "" && !p.busy {
		retry := a.ghostButton(c, "重试浏览器", "重试", false, func() {
			p.close()
			a.startDockBrowser(tab, p.scope)
			tab.browser.retryFocus = true
			// Keep keyboard navigation in the current browser while the
			// disappearing retry button is replaced by loading content.
			root.Focus()
		}).Label("重试浏览器")
		p.restoreRetryFocus(root, retry, windowActive)
		return
	}
	if view := p.host.NativeView(p.id); view != nil {
		ui.Box(c.Key("page-container")).FillWidth().Grow(1).MinHeight(0).Clip().Children(func() {
			ui.WebView(c.Key("page"), view).Fill().Disabled(!control.UserControl).Label("浏览器网页")
			if !control.UserControl {
				// A sibling cover blocks pointer input; disabling the native element also
				// removes it from keyboard traversal until the user takes control.
				if ui.ButtonBase(c.Key("takeover-cover")).Absolute().Left(0).Top(0).Fill().Label("点击接管网页").Clicked() {
					if err := p.host.SetUserControl(p.id, true); err != nil {
						p.err = err.Error()
					}
				}
			}
		})
	} else {
		ui.Column(c).FillWidth().Grow(1).Center().Children(func() {
			text := "正在创建内置网页…"
			if state.Tab.Closed {
				text = "网页已关闭，请新建标签"
			}
			ui.Text(c, text).FontSize(theme.FontBody).TextColor(a.pal.Muted)
		})
	}
}

func (p *dockBrowserPage) restoreRetryFocus(root, target ui.Element, windowActive bool) {
	// Focused is false for every element while the native window is inactive.
	// Deactivation is not a deliberate move to a different browser control.
	if p.retryFocus && !p.busy && windowActive {
		p.retryFocus = false
		// Closing, changing tabs or deliberately focusing another control
		// cancels the handoff; a late result must not steal that focus.
		if root.Focused() {
			target.Focus().ScrollIntoView()
		}
	}
}

// Present the exact same container used by the Agent, retaining its owner.
func (a *App) presentNativeBrowser(id string) {
	a.setActiveTab(id)
	host := a.browserHost()
	ownerID := host.TabOwner(id)
	var owner *chat.Chat
	for ch := range a.conversationDocks {
		if a.browserScopeForChat(ch).SessionID == ownerID {
			owner = ch
			break
		}
	}
	if owner == nil && a.chat != nil && a.browserScopeForChat(a.chat).SessionID == ownerID {
		owner = a.chat
	}
	if owner == nil {
		return
	}
	if a.conversationDocks == nil {
		a.conversationDocks = make(map[*chat.Chat]*conversationDock)
	}
	d := a.conversationDocks[owner]
	if d == nil {
		d = &conversationDock{width: workspaceWidthPreference(a.workspaceWidth), shells: workspaceShells()}
		a.conversationDocks[owner] = d
	}
	a.dockOwner = owner
	inDetails := owner.DetailBrowserVisible()
	d.open = !inDetails
	a.settingsOpen = false
	a.nav = "chat"
	if !inDetails {
		owner.ClosePanel()
	}
	for i, tab := range d.tabs {
		if tab.browser != nil && tab.browser.id == id {
			d.active = i
			if inDetails {
				d.detailBrowserTab = tab
			}
			a.invalidate()
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.next++
	tab := &conversationDockTab{id: d.next, kind: "browser", title: "浏览器", root: owner.ProjectRoot(), browser: &dockBrowserPage{host: host, id: id, ctx: ctx, cancel: cancel, scope: a.browserScopeForChat(owner)}}
	tab.browser.refresh(tab)
	tab.browser.draft = tab.browser.source
	d.tabs = append(d.tabs, tab)
	d.active = len(d.tabs) - 1
	if inDetails {
		d.detailBrowserTab = tab
	}
	a.invalidate()
}
