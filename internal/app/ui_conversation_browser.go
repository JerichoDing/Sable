package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"sable/internal/browser"
	"sable/internal/chat"
	"sable/internal/icons"
	"sable/internal/pi"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type dockBrowserHost interface {
	TabOwner(string) string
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
	draftEdited            bool
	draftRevision          uint64
	pendingAddress         string
	addressField           ui.Handle
	retryFocus             bool
	ctx                    context.Context
	cancel, opCancel       context.CancelFunc
	queue                  []dockBrowserRequest
}

func (a *App) dockBrowserHost() dockBrowserHost {
	if a.dockBrowserOverride != nil {
		return a.dockBrowserOverride
	}
	return a.browserHost()
}

func (a *App) startDockBrowser(tab *conversationDockTab, scope pi.NativeScope) {
	host := a.dockBrowserHost()
	ctx, cancel := context.WithCancel(context.Background())
	p := &dockBrowserPage{host: host, ctx: ctx, cancel: cancel, scope: scope}
	tab.browser = p
	a.createDockBrowser(tab)
}

// Creation and its queued first navigation are bound to this tab's lifetime.
func (a *App) createDockBrowser(tab *conversationDockTab) {
	p := tab.browser
	p.busy, p.err = true, ""
	a.launchWorkspaceIO(func() func() {
		ctx, stop := context.WithTimeout(p.ctx, 30*time.Second)
		defer stop()
		r, err := p.host.NewUserTab(ctx, p.scope)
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
				p.closeTarget()
			} else if p.id == "" {
				p.err = "浏览器未返回可用标签，请重试"
			} else if p.pendingAddress != "" {
				raw := p.pendingAddress
				p.pendingAddress = ""
				a.dockBrowserAction(tab, "navigate", raw)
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
	if raw := state.Tab.URL; raw != "" && raw != p.source {
		p.source = raw
		if !p.draftEdited && p.pendingAddress == "" {
			p.draft = browserDisplayAddress(raw)
		}
	}
	if state.Tab.Title != "" && state.Tab.Title != "about:blank" {
		tab.title = state.Tab.Title
	} else if raw := browserDisplayAddress(state.Tab.URL); raw != "" {
		tab.title = raw
	} else {
		tab.title = "新标签页"
	}
	return state
}

type dockBrowserRequest struct {
	action, target string
	draftRevision  uint64
}

func (a *App) dockBrowserAction(tab *conversationDockTab, action, target string) {
	p := tab.browser
	if p.closed || p.id == "" {
		return
	}
	if len(p.queue) >= 128 {
		p.err = "浏览器暂时繁忙，请稍后再试"
		return
	}
	p.queue = append(p.queue, dockBrowserRequest{action, target, p.draftRevision})
	a.runDockBrowserQueue(tab)
}

func (a *App) runDockBrowserQueue(tab *conversationDockTab) {
	p := tab.browser
	if p.closed || p.busy || len(p.queue) == 0 {
		return
	}
	req, id := p.queue[0], p.id
	p.queue = p.queue[1:]
	p.busy, p.err = true, ""
	ctx, cancel := context.WithTimeout(p.ctx, 30*time.Second)
	p.opCancel = cancel
	a.launchWorkspaceIO(func() func() {
		err := p.host.SetUserControl(id, true)
		if err == nil {
			_, err = p.host.UserOperation(ctx, id, req.action, protocol.BrowserOperation{URL: req.target})
		}
		cancel()
		return func() {
			p.busy, p.opCancel = false, nil
			if p.closed {
				return
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				p.err = err.Error()
			} else if err == nil && req.action == "navigate" && p.draftRevision == req.draftRevision {
				p.draftEdited = false
				state := p.refresh(tab)
				p.draft = browserDisplayAddress(state.Tab.URL)
			}
			a.runDockBrowserQueue(tab)
			a.invalidate()
		}
	})
}

func browserDisplayAddress(raw string) string {
	if raw == "about:blank" {
		return ""
	}
	return raw
}

func (a *App) submitDockBrowserAddress(tab *conversationDockTab) {
	p := tab.browser
	raw := strings.TrimSpace(p.draft)
	if raw == "" || p.closed {
		return
	}
	p.draftRevision++
	p.draftEdited = true
	if p.id == "" {
		p.pendingAddress = raw
		return
	}
	// The browser service owns URL normalization, search and its fallback.
	a.dockBrowserAction(tab, "navigate", raw)
}

func externalBrowserAddress(state browser.PageState) string {
	raw := browserDisplayAddress(state.Tab.URL)
	if state.Tab.Closed || state.Loading || state.Error != "" || state.LocalPreviewPath != "" || raw == "" || browser.ValidateNavigationURL(raw) != nil {
		return ""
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
	root := ui.Column(c.Key("browser-content").Key(tab.id)).Fill().MinHeight(0).Focusable().Label("浏览器操作区")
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
		} else if state.Loading {
			status = "正在加载网页…"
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
		a.namedGhostButton(c, "停止浏览器操作", "停止", p.id == "" || !(p.busy || state.Loading || control.AgentRunning), func() {
			p.queue = nil
			if p.opCancel != nil {
				p.opCancel()
			}
			if err := p.host.SetUserControl(p.id, true); err != nil {
				p.err = err.Error()
			}
			a.dockBrowserAction(tab, "stop", "")
		})
		if a.iconButton(c.Key("new-tab"), icons.Plus, theme.IconSmall, a.pal.Text, "新建浏览器标签").Clicked() {
			newTab()
		}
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
		wasComposing := p.addressComposing
		input := ui.TextInput(c.Key("address"), &p.draft).Grow(1).Basis(0).MinWidth(0).Radius(theme.RadiusInput).
			Placeholder("搜索或输入网址").Label("面板浏览器地址").Disabled(p.id == "" || p.closed)
		input.Bind(&p.addressField)
		if input.Changed() || input.Composing() {
			p.draftRevision++
			p.draftEdited = true
		}
		if p.id != "" && !wasComposing && !input.Composing() && root.FocusWithin() && (root.OverlayShortcut(ui.Cmd, ui.KeyL) || root.OverlayShortcut(ui.Ctrl, ui.KeyL)) {
			p.addressField.SelectAll(c)
		}
		if p.id != "" {
			p.restoreRetryFocus(root, input, windowActive)
		}
		p.addressComposing = input.Composing()
		protectIMEEscape(input)
		// The Enter that finishes a composition must not also navigate. Keep
		// the prior frame's state because TextInput processes the commit first.
		if input.Submitted() && !wasComposing && !p.addressComposing && strings.TrimSpace(p.draft) != "" {
			a.submitDockBrowserAddress(tab)
		}
		handoff := externalBrowserAddress(state)
		if a.iconButton(c.Key("open-external"), icons.External, theme.IconSmall, a.pal.Muted, "用默认浏览器打开当前网页").Disabled(p.id == "" || p.busy || handoff == "").Clicked() {
			c.OpenURLThen(handoff, func(err error) {
				if err != nil && !p.closed {
					p.err = "无法打开默认浏览器：" + err.Error()
				}
			})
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
			p.retryFocus = true
			a.createDockBrowser(tab)
			// Keep keyboard navigation in the current browser while the
			// disappearing retry button is replaced by loading content.
			root.Focus()
		}).Label("重试浏览器")
		p.restoreRetryFocus(root, retry, windowActive)
		return
	}
	// Keep the native target alive on a blank tab. The address bar is the
	// entry point; an empty WKWebView has nothing to display or interact with.
	if p.id != "" && !state.OpenedByAgent && !state.OpenedByPopup && !state.Tab.Closed && !state.Loading && state.LocalPreviewPath == "" && state.Tab.URL == "about:blank" {
		ui.Column(c.Key("new-tab-page")).FillWidth().Grow(1).MinHeight(0).Gap(theme.Space2).Center().Children(func() {
			ui.Icon(c, icons.Globe).Size(theme.IconNav, theme.IconNav).TextColor(a.pal.Muted)
			ui.Text(c, "搜索或输入网址").FontSize(theme.FontBody).TextColor(a.pal.Muted)
			a.ghostButton(c, "focus-address", "输入地址", false, func() { p.addressField.SelectAll(c) })
		})
	} else if view := p.host.NativeView(p.id); view != nil {
		ui.Box(c.Key("page-container")).FillWidth().Grow(1).MinHeight(0).Clip().Children(func() {
			ui.WebView(c.Key("page"), view).Fill().Disabled(!control.UserControl).DimDisabled(false).Label("浏览器网页")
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
			} else if p.id != "" {
				text = "当前环境无法显示内置网页"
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
	host := a.dockBrowserHost()
	ownerID := host.TabOwner(id)
	chats := []*chat.Chat{a.chat, a.chats[1]}
	if a.sessionManager != nil {
		chats = a.sessionManager.All()
	}
	var owner *chat.Chat
	for _, ch := range chats {
		if ch != nil && a.browserScopeForChat(ch).SessionID == ownerID {
			owner = ch
			break
		}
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
	inDetails := owner.DetailBrowserVisible()
	d.open = !inDetails
	// A delayed popup can arrive after the user switched conversations or
	// opened a form. Retain it with its owner without taking over that UI.
	if !a.settingsOpen && a.nav == "chat" && (owner == a.chat || a.split && owner == a.chats[1]) {
		a.dockOwner = owner
		if !inDetails {
			owner.ClosePanel()
		}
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
	d.tabs = append(d.tabs, tab)
	d.active = len(d.tabs) - 1
	if inDetails {
		d.detailBrowserTab = tab
	}
	a.invalidate()
}
