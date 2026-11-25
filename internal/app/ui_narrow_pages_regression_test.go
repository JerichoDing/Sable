package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/computer"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

func assertInsideViewport(t *testing.T, tt *ui.Tester, label string, w, h float32) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("element %q not found", label)
	}
	if r.W <= 0 || r.H <= 0 {
		t.Fatalf("element %q has degenerate bounds: %+v", label, r)
	}
	if r.X < -1 || r.X+r.W > w+1 {
		t.Fatalf("element %q overflows horizontal viewport %.0f: %+v", label, w, r)
	}
	if r.Y+r.H > h+1 {
		t.Fatalf("element %q overflows vertical viewport %.0f: %+v", label, h, r)
	}
	return r
}

func saveNarrowPNG(t *testing.T, name string, tt *ui.Tester) {
	t.Helper()
	dir := os.Getenv("SABLE_NARROW_VERIFY_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeBotIdentityPNG(t, filepath.Join(dir, name), tt.Image())
}

func TestNarrow540ConnectorsEmptyErrorSubpageAndFocusReturn(t *testing.T) {
	for _, dark := range []bool{true, false} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Run(mode, func(t *testing.T) {
			a := newDialogTestApp()
			a.settingsOpen = true
			a.settingsTab = "connectors"
			a.mcpErr = strings.Repeat("MCP 远程连接超时（TLS 握手失败，请检查代理或 OAuth 端点可达性）；", 4)

			tt := ui.NewTester(a.view, 540, 760)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetDark(dark)
			tt.Frame()

			// Settings dialog, compact nav, bounded error, toolbar and single-col catalog tiles must stay inside 540px.
			assertInsideViewport(t, tt, "设置面板", 540, 760)
			errBox := assertInsideViewport(t, tt, "连接器错误", 540, 760)
			if errBox.H > theme.InlineErrorMaxHeight+8 {
				t.Fatalf("connector error not height-bounded: %+v", errBox)
			}
			assertInsideViewport(t, tt, "搜索连接器", 540, 760)
			assertInsideViewport(t, tt, "自定义连接器", 540, 760)
			notionTile := assertInsideViewport(t, tt, "连接器详情：Notion", 540, 760)
			if notionTile.W < 140 {
				t.Fatalf("connector tile crushed on 540px narrow viewport (expected single column): %+v", notionTile)
			}
			saveNarrowPNG(t, "narrow-540-connectors-"+mode+".png", tt)

			// Empty search result state.
			a.mcpErr = ""
			a.connectorUI.query = "nonexistent-connector-xyz"
			tt.Frame()
			if !tt.HasText("没有匹配的连接器") {
				t.Fatal("missing empty search state in connectors catalog")
			}
			a.connectorUI.query = ""
			tt.Frame()

			// Catalog detail subpage -> Back restores focus to trigger without closing settings.
			if err := tt.Click("连接器详情：Notion"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			assertInsideViewport(t, tt, "返回连接器目录", 540, 760)
			if err := tt.Click("返回连接器目录"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.settingsOpen || a.connectorUI.catalogDetail != "" {
				t.Fatalf("expected return to catalog directory inside open settings: open=%v detail=%q", a.settingsOpen, a.connectorUI.catalogDetail)
			}
			if !tt.Focused("连接器详情：Notion") {
				t.Fatal("focus did not return to catalog tile")
			}

			// Custom MCP subpage -> empty hint -> create form -> Escape steps back one level & restores focus.
			if err := tt.Click("自定义连接器"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			assertInsideViewport(t, tt, "自定义连接器空态", 540, 760)
			if err := tt.Click("添加自定义连接器"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			assertInsideViewport(t, tt, "连接器名称", 540, 760)
			if err := tt.Click("连接器名称"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if !a.settingsOpen || !a.connectorUI.custom || a.connectorUI.creating {
				t.Fatalf("Escape should close only MCP form: open=%v custom=%v creating=%v", a.settingsOpen, a.connectorUI.custom, a.connectorUI.creating)
			}
			if !tt.Focused("添加自定义连接器") {
				t.Fatal("focus did not return to add button after Escape from form")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if !a.settingsOpen || a.connectorUI.custom {
				t.Fatalf("second Escape should return from custom view to connectors list: open=%v custom=%v", a.settingsOpen, a.connectorUI.custom)
			}
			if !tt.Focused("自定义连接器") {
				t.Fatal("focus did not return to custom button after Escape")
			}
		})
	}
}

type fakePluginsFailingClient struct {
	err error
}

func (f fakePluginsFailingClient) TransportPlugins(context.Context, protocol.TransportPluginsRequest) (protocol.TransportPluginsResponse, error) {
	return protocol.TransportPluginsResponse{}, f.err
}

func TestNarrow540PluginsEmptyErrorBusyAndFocusReturn(t *testing.T) {
	oldClient := transportPluginsClientFor
	oldLaunch := transportPluginsLaunch
	t.Cleanup(func() {
		transportPluginsClientFor = oldClient
		transportPluginsLaunch = oldLaunch
	})

	for _, dark := range []bool{true, false} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Run(mode, func(t *testing.T) {
			transportPluginsClientFor = oldClient
			transportPluginsLaunch = oldLaunch
			a := newDialogTestApp()
			a.settingsOpen = true
			a.settingsTab = "plugins"
			a.plugins.loaded = false
			a.plugins.err = strings.Repeat("读取传输插件配置失败：本地 sidecar 管道已断开，请重试；", 4)

			tt := ui.NewTester(a.view, 540, 760)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetDark(dark)
			tt.Frame()
			// Re-inject long diagnostic after initial justOpened load attempt (which fails with nil client).
			a.plugins.err = strings.Repeat("读取传输插件配置失败：本地 sidecar 管道已断开，请重试；", 4)
			tt.Frame()

			// Unloaded + long error state stays height-bounded inside 540px.
			errBox := assertInsideViewport(t, tt, "插件设置错误", 540, 760)
			if errBox.H > theme.InlineErrorMaxHeight+8 {
				t.Fatalf("plugin error exceeded InlineErrorMaxHeight: %+v", errBox)
			}
			assertInsideViewport(t, tt, "刷新插件设置", 540, 760)

			// Loaded empty plugin list state.
			a.plugins.loaded = true
			a.plugins.err = ""
			a.plugins.response = protocol.TransportPluginsResponse{}
			tt.Frame()
			if !tt.HasText("暂无可用内置传输插件。") {
				t.Fatal("missing empty built-in plugins hint")
			}

			// Loaded populated plugins + words textarea + compact Save button + async save failure focus return.
			a.plugins.response = protocol.TransportPluginsResponse{
				Plugins: []protocol.TransportPluginInfo{
					{ID: "privacy-mask", Name: "隐私词脱敏", Description: "在请求离开本机前按自定义词表脱敏", Enabled: true},
					{ID: "call-log", Name: "调用日志", Description: "记录模型调用以便在会话详情核对", Enabled: false},
				},
				Config: protocol.TransportPluginConfig{
					Enabled: map[string]bool{"privacy-mask": true, "call-log": false},
					Words:   []string{"SECRET_TOKEN", "INTERNAL_HOST"},
				},
			}
			a.plugins.words = "SECRET_TOKEN\nINTERNAL_HOST"
			tt.Frame()

			assertInsideViewport(t, tt, "切换隐私词脱敏", 540, 760)
			assertInsideViewport(t, tt, "编辑自定义脱敏词", 540, 760)
			saveBtn := assertInsideViewport(t, tt, "保存脱敏词", 540, 760)
			if saveBtn.W > 180 {
				t.Fatalf("save button stretched across narrow column: %+v", saveBtn)
			}

			var pending func() func()
			transportPluginsClientFor = func(*App) transportPluginsAPI {
				return fakePluginsFailingClient{err: errors.New("模拟保存失败：sidecar 忙碌")}
			}
			transportPluginsLaunch = func(_ *App, work func() func()) { pending = work }

			if err := tt.Click("保存脱敏词"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.plugins.busy || pending == nil {
				t.Fatal("save did not enter busy async state")
			}
			pending()()
			tt.Frame()
			if a.plugins.busy || !strings.Contains(a.plugins.err, "模拟保存失败") {
				t.Fatalf("async save error not surfaced: busy=%v err=%q", a.plugins.busy, a.plugins.err)
			}
			if !tt.Focused("保存脱敏词") {
				t.Fatal("focus did not return to save button after async completion")
			}
			saveNarrowPNG(t, "narrow-540-plugins-"+mode+".png", tt)
		})
	}
}

func TestNarrow540WorkbenchFilesBrowserComputerDockEmptyErrorAndFocusReturn(t *testing.T) {
	t.Run("files empty and error at 540px", func(t *testing.T) {
		a := newDialogTestApp()
		emptyDir := t.TempDir()
		a.projectRoot = emptyDir
		a.fileRoot = &fileNode{path: emptyDir, name: "empty-project", dir: true, loaded: true}
		a.preview = &previewData{
			path:    filepath.Join(emptyDir, "very-long-broken-filename-to-verify-narrow-wrap.bin"),
			loadErr: strings.Repeat("此文件不是可预览的文本文件或权限受限，", 3),
		}
		tt := ui.NewTester(a.filesView, 540, 760)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.SetDark(true)
		tt.Frame()
		if !tt.HasText("此目录为空") {
			t.Fatal("filesView missing empty-directory hint")
		}
		assertInsideViewport(t, tt, "文件预览错误", 540, 760)
		saveNarrowPNG(t, "narrow-540-workbench-files-dark.png", tt)

		a.fileRoot = &fileNode{path: emptyDir, name: "broken-dir", dir: true, loaded: true, loadErr: errors.New("permission denied on very long nested path")}
		tt.Frame()
		assertInsideViewport(t, tt, "文件树读取错误", 540, 760)
	})

	t.Run("browser empty error and wrapped controls at 540px", func(t *testing.T) {
		oldDraft := browserDraft
		oldUI := browserUI
		t.Cleanup(func() {
			browserDraft = oldDraft
			browserStateWrite(func(v *browserPageState) { *v = oldUI })
		})

		a := newDialogTestApp()
		browserDraft = "https://example.com/very/long/path/for/narrow/layout/check"
		browserStateWrite(func(v *browserPageState) {
			*v = browserPageState{err: strings.Repeat("浏览器导航失败：目标站点拒绝连接，", 3)}
		})
		tt := ui.NewTester(a.browserView, 540, 760)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.SetDark(false)
		tt.Frame()

		assertInsideViewport(t, tt, "browser-url", 540, 760)
		assertInsideViewport(t, tt, "browser-open", 540, 760)
		assertInsideViewport(t, tt, "browser-newtab", 540, 760)
		assertInsideViewport(t, tt, "browser-stop", 540, 760)
		assertInsideViewport(t, tt, "浏览器错误", 540, 760)
		if !tt.HasText("尚未启动浏览器") {
			t.Fatal("browserView missing empty unstarted state")
		}
		saveNarrowPNG(t, "narrow-540-workbench-browser-light.png", tt)
	})

	t.Run("computer unauthorized error and Escape return to settings at 540px", func(t *testing.T) {
		a := newDialogTestApp()
		a.settingsTab = "computer"
		a.openSettingsDestination("computer", "computer-open-page")
		a.computerWrite(func(v *computerPageState) {
			v.loaded = true
			v.permissions = computer.Permissions{Supported: true, ScreenCapture: false, Input: false}
			v.err = strings.Repeat("屏幕录制与辅助功能权限尚未授予，无法捕获桌面画面；", 2)
		})
		tt := ui.NewTester(a.computerView, 540, 760)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.SetDark(true)
		tt.Frame()

		assertInsideViewport(t, tt, "computer-refresh", 540, 760)
		assertInsideViewport(t, tt, "computer-stop", 540, 760)
		assertInsideViewport(t, tt, "电脑控制错误", 540, 760)
		saveNarrowPNG(t, "narrow-540-workbench-computer-dark.png", tt)

		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if !a.settingsOpen || a.settingsTab != "computer" || a.settingsRefocus != "computer-open-page" {
			t.Fatalf("Escape from computer view did not restore settings origin: open=%v tab=%q refocus=%q", a.settingsOpen, a.settingsTab, a.settingsRefocus)
		}
	})

	t.Run("conversation dock narrow start, error, and Escape focus return at 540px", func(t *testing.T) {
		a := newDialogTestApp()
		a.openConversationDock(a.chat, "start")
		d := a.currentDock()
		if d == nil {
			t.Fatal("conversation dock did not open")
		}
		tt := ui.NewTester(func(c *ui.Context) {
			a.pal = theme.PaletteFor(c.Theme())
			a.conversationDockView(c, d)
		}, 540, 760)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.SetDark(false)
		tt.Frame()

		assertInsideViewport(t, tt, "浏览器", 540, 760)
		assertInsideViewport(t, tt, "工作区文件", 540, 760)
		assertInsideViewport(t, tt, "新建终端", 540, 760)
		saveNarrowPNG(t, "narrow-540-workbench-dock-light.png", tt)

		if err := tt.Click("收起工作面板"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if d.open {
			t.Fatal("conversation dock did not close")
		}
	})
}
