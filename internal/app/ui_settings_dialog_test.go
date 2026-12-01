package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

// newDialogTestApp 构造可直接渲染主 view 的最小 App（会话页 + 空状态）。
func newDialogTestApp() *App {
	a := &App{nav: "chat"}
	a.memoryEditorState = &memoryEditorState{}
	a.chat = chat.New("")
	a.chat.OnToggleSidebar = a.toggleSidebar
	a.chat.SidebarCollapsed = func() bool { return a.frameLayout.rail }
	return a
}

// TestSidebarSettingsEntry 侧栏不再有「设置」导航项；设置入口只剩
// 底部行的齿轮按钮（无障碍标签「打开设置」）。
func TestSidebarSettingsEntry(t *testing.T) {
	a := newDialogTestApp()
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if _, ok := tt.Find("设置"); ok {
		t.Fatal("侧栏仍有「设置」导航项")
	}
	if _, ok := tt.Find("打开设置"); !ok {
		t.Fatal("底部齿轮设置入口缺失")
	}
}

// TestSettingsDialogOpenClose 齿轮打开弹窗、tab 可切换、ESC 关闭、
// 重开记住上次 tab。
func TestSettingsDialogOpenClose(t *testing.T) {
	a := newDialogTestApp()
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if err := tt.Click("打开设置"); err != nil {
		t.Fatalf("点击齿轮失败：%v", err)
	}
	tt.Frame()
	if !a.settingsOpen {
		t.Fatal("齿轮未打开设置弹窗")
	}
	if !tt.HasText("默认模型") {
		t.Fatal("弹窗缺「通用」tab 内容")
	}

	if err := tt.Click("高级"); err != nil {
		t.Fatalf("切换「高级」tab 失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("sidecar 路径") {
		t.Fatal("「高级」tab 缺 sidecar 行")
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("ESC 未关闭设置弹窗")
	}

	// 重开记住上次 tab（加分项的行为守卫）。
	if err := tt.Click("打开设置"); err != nil {
		t.Fatalf("再次点击齿轮失败：%v", err)
	}
	tt.Frame()
	if !a.settingsOpen || !tt.HasText("sidecar 路径") {
		t.Fatal("重开未回到上次的「高级」tab")
	}
}

func TestSettingsDSBotDomainTabsRemainVisibleAndHonest(t *testing.T) {
	a := newDialogTestApp()
	a.settingsOpen = true
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	for _, tab := range []struct {
		label, content string
	}{
		{"Bot", "使用真实团队数据管理 Bot 身份"},
		{"群聊", "创建群聊并管理成员"},
		{"IM", "IM 渠道尚未接入"},
		{"电脑操控", "选择屏幕或窗口"},
		// Usage now has real repository-backed behavior tests in ui_settings_usage_test.go.
		{"密钥", "模型 API Key 已可在本机模型配置中保存"},
		{"Agent 预设", "可复用 Agent 预设"},
	} {
		if err := tt.Click(tab.label); err != nil {
			t.Fatalf("打开 %s: %v", tab.label, err)
		}
		if !tt.HasText(tab.content) {
			t.Fatalf("%s 缺少准确的领域状态", tab.label)
		}
	}
}

func TestSettingsFeaturePageActionsUseExistingDestinations(t *testing.T) {
	for _, tc := range []struct {
		tab, action, wantTab, wantNav string
	}{
		{"bots", "打开 Bot 管理", "bots", "team"},
		{"group-chats", "打开群聊管理", "group-chats", "team"},
		{"computer", "打开电脑操控", "computer", "computer"},
		{"secrets", "前往模型设置", "models", "chat"},
		{"agent-presets", "前往本地 Agent", "local-agents", "chat"},
	} {
		t.Run(tc.tab, func(t *testing.T) {
			a := newDialogTestApp()
			a.settingsOpen, a.settingsTab = true, tc.tab
			if tc.wantNav == "team" {
				// A previous deep page must not override this explicit destination.
				a.teamUI.capabilityBot = "old-capability-bot"
				a.teamUI.automationBot = "old-automation-bot"
				a.teamUI.groupOpen = "old-group"
				a.pushTeamRoute()
			}
			tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
			tt.Frame()
			if err := tt.Click(tc.action); err != nil {
				t.Fatal(err)
			}
			// Target the accessible button itself, then render the resulting
			// route; do not infer a completed navigation from a text-node hit.
			tt.Frame()
			if tc.tab == "group-chats" && a.teamUI.tab != 1 {
				t.Fatal("group settings opened the Bot list")
			}
			if a.settingsTab != tc.wantTab || a.nav != tc.wantNav {
				t.Fatalf("tab=%s nav=%s, want tab=%s nav=%s", a.settingsTab, a.nav, tc.wantTab, tc.wantNav)
			}
			if tc.wantNav == "team" && (a.teamUI.capabilityBot != "" || a.teamUI.automationBot != "" || a.teamUI.groupOpen != "" || a.teamUI.routes.Len() != 0) {
				t.Fatal("settings management entry reopened a stale deep page")
			}
			if tc.wantTab == tc.tab && a.settingsOpen {
				t.Fatal("workspace action left the settings modal open")
			}
			if tc.wantTab != tc.tab && !a.settingsOpen {
				t.Fatal("internal settings action closed the modal")
			}
		})
	}
}

// TestAttachedDirsSettings 设置·数据 tab 的附加目录分区（PP-04）：
// 空态、添加（合法路径）、去重、移除；非法路径按钮不可用。
func TestAttachedDirsSettings(t *testing.T) {
	a := newDialogTestApp()
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	dir := t.TempDir()
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if err := tt.Click("打开设置"); err != nil {
		t.Fatalf("打开设置失败：%v", err)
	}
	tt.Frame()
	if err := tt.Click("数据与存储"); err != nil {
		t.Fatalf("切 tab 失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("附加目录") {
		t.Fatal("附加目录分区缺失")
	}
	if !tt.HasText("暂无附加目录") {
		t.Fatal("空态文案缺失")
	}

	// 输入合法目录路径并添加。
	if err := tt.Click("授权目录路径"); err != nil {
		t.Fatalf("聚焦输入框失败：%v", err)
	}
	tt.Type(dir)
	tt.Frame()
	if err := tt.Click("添加授权目录"); err != nil {
		t.Fatalf("点击添加失败：%v", err)
	}
	tt.Frame()
	dirs := a.attachedDirs()
	if len(dirs) != 1 || dirs[0] != dir {
		t.Fatalf("after add: %v", dirs)
	}

	// 重复添加同一目录：去重。
	if err := tt.Click("授权目录路径"); err != nil {
		t.Fatalf("再次聚焦失败：%v", err)
	}
	tt.Type(dir)
	tt.Frame()
	if err := tt.Click("添加授权目录"); err != nil {
		t.Fatal("重复添加点击失败")
	}
	tt.Frame()
	if got := a.attachedDirs(); len(got) != 1 {
		t.Fatalf("dedup failed: %v", got)
	}

	// 移除。
	if err := tt.Click("移除授权目录 " + dir); err != nil {
		t.Fatalf("移除失败：%v", err)
	}
	tt.Frame()
	if got := a.attachedDirs(); len(got) != 0 {
		t.Fatalf("remove failed: %v", got)
	}
}

func TestSettingsSearchCompositionKeepsDialogOpen(t *testing.T) {
	a := newDialogTestApp()
	a.settingsOpen = true
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	if !tt.Focused("搜索设置") {
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if !tt.Focused("搜索设置") {
		t.Fatal("keyboard entry did not focus settings search")
	}
	tt.Compose("shuru", 5)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.settingsOpen {
		t.Fatal("Escape dismissed settings while the input method was composing")
	}
}
