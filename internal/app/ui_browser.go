// 浏览器页（PP-08 Task 2）：地址栏 + tab 列表 + 提取/截图。
//
// 生产页面由应用内原生 WebView 承载；测试通过接口注入。
//
// 状态矩阵（tab 行）：
//
//	active → Accent ✓ 标记 + 前台（点击 Activate）
//	其他   → ○ 标记；点击切前台
//	关闭按钮 → 所有行（含 active）
package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/browser"
	bizcomponents "mygo-pilot/internal/business/components"
	"mygo-pilot/internal/cdp"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/theme"
)

// TabAPI 是 tab 操作面（cdp.Tab 满足；测试 fake 用 wrapper）。
type TabAPI interface {
	ID() string
	Navigate(url string) error
	Title() (string, error)
	URL() (string, error)
	ExtractText() (string, error)
	Screenshot(path string) error
	Activate() error
	Close() error
}

// BrowserAPI 是浏览器页依赖面（cdp.Browser 满足；测试 fake）。
type BrowserAPI interface {
	NewTab() (TabAPI, error)
	Tabs() []TabAPI
	Close()
}

// browserDraft 是地址栏草稿。
var browserDraft string

// browserUI stores the last result. Production callbacks are dispatched to the
// window; the lock also protects headless clients whose onMain runs inline.
type browserPageState struct {
	extract, shot, err string
	busy               bool
	preview            *ui.Bitmap
}

var browserUI browserPageState
var browserStateMu sync.RWMutex

func browserStateRead() (extract, shot, err string) {
	browserStateMu.RLock()
	defer browserStateMu.RUnlock()
	return browserUI.extract, browserUI.shot, browserUI.err
}
func browserStateReadErr() string { _, _, err := browserStateRead(); return err }
func browserBusy() bool {
	browserStateMu.RLock()
	defer browserStateMu.RUnlock()
	return browserUI.busy
}
func browserStateWrite(fn func(*browserPageState)) {
	browserStateMu.Lock()
	defer browserStateMu.Unlock()
	fn(&browserUI)
}

// browserAdapter adapts the host container to the legacy browser controls.
type browserAdapter struct{ b browser.Engine }

func (a browserAdapter) NewTab() (TabAPI, error) { return a.b.NewTabContext(context.Background()) }
func (a browserAdapter) Tabs() []TabAPI {
	tabs := a.b.Tabs()
	out := make([]TabAPI, len(tabs))
	for i, t := range tabs {
		out[i] = t
	}
	return out
}
func (a browserAdapter) Close() { a.b.Close() }

// browserFor 返回浏览器单例（懒启动；失败记错误）。测试经
// browserOverride 注入（优先）。
func (a *App) browserFor(ctx context.Context) (BrowserAPI, error) {
	if a.browserOverride != nil {
		return a.browserOverride, nil
	}
	b, err := a.browserHost().Browser(ctx)
	if err != nil {
		return nil, err
	}
	return browserAdapter{b}, nil
}

// browserView 是浏览器页主体。
func (a *App) browserView(c *ui.Context) {
	a.pal = theme.PaletteFor(c.Theme())
	w, _ := c.Size()
	padX := float32(pagePad)
	if w < theme.NarrowViewportWidth {
		padX = theme.Space4
	}
	ui.Scroll(c.Key("browser-page")).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(topBar(c)+theme.Space5, padX, theme.Space5, padX).Gap(theme.Space4).Children(func() {
			a.pageHeading(c, "浏览器", "与 Agent 共享页面 · 会话标签独立 · 操作可停止")
			// 地址栏。
			ui.Box(c).Padding(theme.Space2, theme.Space3).Radius(theme.RadiusCard).
				Background(a.pal.Surface).Children(func() {
				ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
					ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
						urlIn := ui.TextInput(c, &browserDraft).Placeholder("https://…").Grow(1).Basis(0).MinWidth(theme.MemberIdentityMinWidth).Label("browser-url")
						protectIMEEscape(urlIn)
						if urlIn.Submitted() && strings.TrimSpace(browserDraft) != "" {
							a.browserOpenURL(browserDraft)
						}
						a.namedGhostButton(c, "browser-open", "打开", browserBusy() || strings.TrimSpace(browserDraft) == "", func() { a.browserOpenURL(browserDraft) })
						a.namedGhostButton(c, "browser-newtab", "新标签", browserBusy(), a.browserNewTab)
						a.namedGhostButton(c, "browser-stop", "停止", !browserBusy(), a.browserStop)
					})
					errText := browserStateReadErr()
					if errText != "" {
						ui.Text(c, errText).Label("浏览器错误").FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
					}
					if browserBusy() {
						ui.Text(c, "正在操作…").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
					}
				})
			})
			// Tab 列表。
			a.pageSection(c, "标签页")
			a.browserTabList(c)
			// 操作区。
			a.pageSection(c, "提取与截图")
			a.browserOps(c)
			a.browserAudit(c)
		})
	})
}

// browserOpenURL 在激活 tab 导航（无 tab 则先建）。
func (a *App) browserOpenURL(url string) {
	url = strings.TrimSpace(url)
	if url == "" || browserBusy() {
		return
	}
	id, scope := a.activeTabID(), a.browserUserScope()
	a.browserRun(func(ctx context.Context) (func(), error) {
		b, err := a.browserFor(ctx)
		if err != nil {
			return nil, err
		}
		var tab TabAPI
		for _, t := range b.Tabs() {
			if t.ID() == id {
				tab = t
				break
			}
		}
		if tab == nil {
			tab, err = a.newBrowserTab(ctx, b, scope)
			if err != nil {
				return nil, err
			}
		}
		if _, err = browserTabAction(ctx, tab, "navigate", cdp.Operation{URL: url}); err == nil {
			_, err = browserTabAction(ctx, tab, "present", cdp.Operation{})
		}
		return func() { a.setActiveTab(tab.ID()) }, err
	})
}

func (a *App) browserNewTab() {
	if browserBusy() {
		return
	}
	scope := a.browserUserScope()
	a.browserRun(func(ctx context.Context) (func(), error) {
		b, err := a.browserFor(ctx)
		if err != nil {
			return nil, err
		}
		tab, err := a.newBrowserTab(ctx, b, scope)
		if err != nil {
			return nil, err
		}
		_, err = browserTabAction(ctx, tab, "present", cdp.Operation{})
		return func() { a.setActiveTab(tab.ID()) }, err
	})
}

// existingBrowser is read-only: reading a page must not create a browser container.
func (a *App) existingBrowser() BrowserAPI {
	if a.browserOverride != nil {
		return a.browserOverride
	}
	if b := a.browserHost().Existing(); b != nil {
		return browserAdapter{b}
	}
	return nil
}

// browserTabList 渲染 tab 列表。
func (a *App) browserTabList(c *ui.Context) {
	b := a.existingBrowser()
	if b == nil {
		ui.Text(c, "（尚未启动浏览器——输入地址或点「新标签」）").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
		return
	}
	tabs := b.Tabs()
	activeID := a.activeTabID()
	if len(tabs) == 0 {
		ui.Text(c, "（无标签——输入地址或点「新标签」）").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
		return
	}
	for _, t := range tabs {
		tab := t
		ui.Box(c.Key("browser-tab-"+tab.ID())).Padding(theme.Space2, theme.Space3).
			Radius(theme.RadiusCard).Background(a.pal.Surface).Children(func() {
			ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
				selected := activeID == tab.ID()
				mark, markCol := icons.Circle, a.pal.Muted
				if selected {
					mark, markCol = icons.CheckCircle, a.pal.AccentInk
				}
				ui.Icon(c, mark).Size(theme.IconBody, theme.IconBody).TextColor(markCol).Shrink(0)
				title, url := tabMeta(tab)
				ui.Column(c).Grow(1).Basis(0).MinWidth(theme.SettingsSliderWidth).Gap(theme.SpaceHalf).Children(func() {
					ui.Text(c, title).FontSize(theme.FontSecondary).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(title)
					ui.Text(c, url).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(url)
					if owner := a.browserHost().TabOwner(tab.ID()); owner != "" {
						ui.Text(c, "会话 "+owner[:min(8, len(owner))]).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
					}
				})
				a.namedGhostButton(c, "browser-tab-activate-"+tab.ID(), map[bool]string{true: "当前", false: "切换"}[selected], false, func() { a.browserActivate(tab) })
				a.namedGhostButton(c, "browser-tab-close-"+tab.ID(), "关闭", false, func() { a.browserCloseTab(tab) })
			})
		})
	}
}

// browserOps 提取/截图行。
func (a *App) browserOps(c *ui.Context) {
	b := a.existingBrowser()
	disabled := b == nil || a.activeTab(b) == nil || browserBusy()
	ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
			for _, item := range []struct{ action, label string }{{"back", "后退"}, {"forward", "前进"}, {"reload", "刷新"}} {
				a.namedGhostButton(c, "browser-"+item.action, item.label, disabled, func() { a.browserCommand(item.action) })
			}
		})
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
			a.namedGhostButton(c, "browser-extract", "提取文本", disabled, func() { a.browserExtract(b) })
			a.namedGhostButton(c, "browser-screenshot", "截图", disabled, func() { a.browserScreenshot(b) })
			a.namedGhostButton(c, "browser-download", "下载地址", disabled || strings.TrimSpace(browserDraft) == "", a.browserDownload)
		})
		extract, shot, _ := browserStateRead()
		browserStateMu.RLock()
		preview := browserUI.preview
		browserStateMu.RUnlock()
		screenMode := bizcomponents.AgentScreenModeWorking
		screenAvail := bizcomponents.AgentScreenEmpty
		screenStatus := "点击“截图”捕获托管浏览器当前标签页画面"
		if browserBusy() {
			screenMode = bizcomponents.AgentScreenModeLoading
			screenStatus = "正在操作…"
		} else if preview != nil {
			screenAvail = bizcomponents.AgentScreenAvailable
			screenStatus = shot
		}
		var screenSlot func()
		if preview != nil {
			bmp := preview
			screenSlot = func() {
				ui.Image(c, bmp).Fill().Fit(ui.Contain).Label("browser-screenshot-preview")
			}
		}
		bizcomponents.AgentScreen(c, bizcomponents.AgentScreenProps{
			Model: bizcomponents.AgentScreenModel{
				Key:          "browser-agent-screen",
				Mode:         screenMode,
				Availability: screenAvail,
				Title:        "托管浏览器画面",
				StatusText:   screenStatus,
				Height:       theme.BrowserPreviewHeight,
			},
			ScreenSlot: screenSlot,
			Sound:      a.clickAudioService(),
		})
		if shot != "" {
			ui.Text(c, shot).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Selectable()
		}
		if extract != "" {
			components.Inset(c, "browser-extract-wrap", func() {
				ui.Scroll(c.Key("browser-extract-text")).MaxHeight(theme.BrowserTextMaxHeight - 2*theme.Space2).Children(func() {
					ui.Text(c, extract).FontSize(theme.FontCaption).TextColor(a.pal.Text).Selectable()
				})
			})
		}
	})
}

// browserExtract 提取激活 tab 文本。
func (a *App) browserExtract(b BrowserAPI) {
	t := a.activeTab(b)
	if t == nil || browserBusy() {
		return
	}
	a.browserRun(func(ctx context.Context) (func(), error) {
		r, err := browserTabAction(ctx, t, "extract", cdp.Operation{})
		return func() {
			if a.activeTabID() == t.ID() {
				browserStateWrite(func(v *browserPageState) { v.extract = r.Text })
			}
		}, err
	})
}

func (a *App) browserScreenshot(b BrowserAPI) {
	t := a.activeTab(b)
	if t == nil || browserBusy() {
		return
	}
	a.browserRun(func(ctx context.Context) (func(), error) {
		var path string
		var err error
		if a.browserOverride == nil {
			result, e := a.browserHost().UserOperation(ctx, t.ID(), "screenshot", protocol.BrowserOperation{})
			path, err = result.ArtifactPath, e
		} else {
			home, _ := os.UserHomeDir()
			path = filepath.Join(settings.DataRoot(home), "screenshots", fmt.Sprintf("%d.png", time.Now().UnixNano()))
			err = t.Screenshot(path)
		}
		if err != nil {
			return nil, err
		}
		var preview *ui.Bitmap
		if data, e := os.ReadFile(path); e == nil {
			preview, err = ui.DecodeBitmap(data)
		} else if a.browserOverride == nil {
			err = e
		}
		return func() {
			if a.activeTabID() == t.ID() {
				browserStateWrite(func(v *browserPageState) { v.shot, v.preview = path, preview })
			}
		}, err
	})
}

func (a *App) browserActivate(t TabAPI) {
	a.browserRun(func(ctx context.Context) (func(), error) {
		_, err := browserTabAction(ctx, t, "present", cdp.Operation{})
		return func() { a.setActiveTab(t.ID()) }, err
	})
}

// --- 激活 tab 跟踪（App 字段：activeBrowserTab） ---

func (a *App) activeTabID() string {
	a.browserMu.Lock()
	defer a.browserMu.Unlock()
	return a.activeBrowserTab
}
func (a *App) setActiveTab(id string) {
	a.browserMu.Lock()
	defer a.browserMu.Unlock()
	if a.activeBrowserTab != id {
		browserStateWrite(func(v *browserPageState) { v.extract, v.shot, v.preview = "", "", nil })
	}
	a.activeBrowserTab = id
}

// activeTab never silently replaces a tab that the user closed.
func (a *App) activeTab(b BrowserAPI) TabAPI {
	if b == nil {
		return nil
	}
	tabs := b.Tabs()
	if len(tabs) == 0 {
		return nil
	}
	for _, t := range tabs {
		if t.ID() == a.activeTabID() {
			return t
		}
	}
	return nil
}

// tabMeta 取 tab 标题/URL（容错：导航前 about:blank）。
func tabMeta(t TabAPI) (title, url string) {
	if cached, ok := t.(interface{ CachedMetadata() cdp.Metadata }); ok {
		m := cached.CachedMetadata()
		title = m.Title
		if title == "" {
			title = "（无标题）"
		}
		return title, m.URL
	}
	// Legacy test adapters keep the small synchronous interface; production
	// tabs always use the cached branch above and never query CDP while drawing.
	title, err := t.Title()
	if err != nil || title == "" {
		title = "（无标题）"
	}
	url, err = t.URL()
	if err != nil {
		url = ""
	}
	return title, url
}

func (a *App) browserCommand(action string) {
	t := a.activeTab(a.existingBrowser())
	if t == nil || browserBusy() {
		return
	}
	a.browserRun(func(ctx context.Context) (func(), error) {
		_, err := browserTabAction(ctx, t, action, cdp.Operation{})
		return nil, err
	})
}
func (a *App) browserCloseTab(t TabAPI) {
	a.browserRun(func(ctx context.Context) (func(), error) {
		var err error
		if a.browserOverride != nil {
			err = t.Close()
		} else {
			_, err = a.browserHost().UserOperation(ctx, t.ID(), "close", protocol.BrowserOperation{})
		}
		return func() {
			if a.activeTabID() == t.ID() {
				a.setActiveTab("")
			}
		}, err
	})
}
func (a *App) browserDownload() {
	t := a.activeTab(a.existingBrowser())
	url := strings.TrimSpace(browserDraft)
	if t == nil || url == "" || browserBusy() {
		return
	}
	a.browserRun(func(ctx context.Context) (func(), error) {
		r, err := a.browserHost().UserOperation(ctx, t.ID(), "download", protocol.BrowserOperation{URL: url})
		return func() {
			if a.activeTabID() == t.ID() {
				browserStateWrite(func(v *browserPageState) { v.extract = "下载已保存：" + r.ArtifactPath })
			}
		}, err
	})
}
func (a *App) browserAudit(c *ui.Context) {
	entries := a.browserHost().Audit("")
	if len(entries) == 0 {
		return
	}
	a.pageSection(c, "操作记录")
	for _, entry := range entries[max(0, len(entries)-12):] {
		status := "完成"
		color := a.pal.Muted
		if entry.Failed {
			status = "未完成"
			color = a.pal.Danger
		}
		ui.Text(c, entry.TabID+" · "+entry.Action+" · "+status).FontSize(theme.FontCaption).TextColor(color).SingleLine().Ellipsis("…")
	}
}
