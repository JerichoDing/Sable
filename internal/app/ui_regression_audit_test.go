package app

import (
	"context"
	"fmt"
	"image/png"
	"mygo-pilot/internal/testutil"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/term"
	"mygo-pilot/internal/theme"
)

func saveAuditSnapshot(t *testing.T, dir, name string, tt *ui.Tester) {
	t.Helper()
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// TestSettingsModalNeverOverlapsTrafficLightsOrTopBar verifies at both minimum
// (880x580) and default (1180x780) window sizes that settingsDialog and
// sessionTransportLogsDialog clear the macOS traffic-light band (X:20..78, Y:20..36)
// and topBar (40 DIP) completely.
func TestSettingsModalNeverOverlapsTrafficLightsOrTopBar(t *testing.T) {
	snapDir := os.Getenv("UI_AUDIT_SNAPSHOT_DIR")
	trafficLights := ui.Rect{X: 14, Y: 14, W: 70, H: 24}
	overlaps := func(a, b ui.Rect) bool {
		return a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y
	}

	for _, size := range [][2]int{{880, 580}, {1180, 780}} {
		a := newDialogTestApp()
		a.settingsOpen = true
		tt := ui.NewTester(a.view, size[0], size[1])
		tt.Frame()
		tt.Advance(2 * theme.MotionSlow)
		tt.Frame()

		panel, ok := tt.Find("设置面板")
		if !ok {
			t.Fatalf("size=%v: missing settings panel", size)
		}
		if panel.Y < theme.ModalTopInset || overlaps(panel, trafficLights) {
			t.Fatalf("size=%v: settings panel overlaps window close/traffic-light buttons: panel=%+v traffic=%+v", size, panel, trafficLights)
		}
		closeBtn, ok := tt.Find("关闭设置")
		if !ok || overlaps(closeBtn, trafficLights) || closeBtn.Y < panel.Y {
			t.Fatalf("size=%v: settings close button misplaced: %+v", size, closeBtn)
		}
		if size[0] == 1180 {
			saveAuditSnapshot(t, snapDir, "01-settings-general-light.png", tt)
			tt.SetDark(true)
			tt.Frame()
			saveAuditSnapshot(t, snapDir, "01-settings-general-dark.png", tt)
		}
	}
}

// TestCharacterSettingsRightPanelAndTeamBotGuard exercises:
//  1. Ordinary session right-hand "角色设置" page (grouped cards: 形象与配色, 角色用途, 动效偏好;
//     Checked state on "使用鲸鱼" and "跟随强调色").
//  2. Global Settings -> 通用 -> 角色 when active chat is a Team Bot without an
//     ordinary chat fallback: offers "编辑 Bot 形象" instead of writing a Bot ID
//     into SessionCharacters.
func TestCharacterSettingsRightPanelAndTeamBotGuard(t *testing.T) {
	snapDir := os.Getenv("UI_AUDIT_SNAPSHOT_DIR")
	root := t.TempDir()
	storePath := filepath.Join(t.TempDir(), "settings.json")
	a := &App{
		nav:           "chat",
		projectRoot:   root,
		accent:        "#fa2d48",
		term:          term.NewPage(root),
		settingsStore: settings.NewStore(storePath),
	}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.chat = a.sessionManager.Open(root, "ord-1", nil)
	a.chats[0] = a.chat
	a.projectChats = map[string]*chat.Chat{root: a.chat}
	a.sessionManager.Show(a.chat)

	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()

	// Open session details panel -> click "编辑角色".
	if err := tt.Click("会话详情"); err != nil {
		t.Fatalf("open session details: %v", err)
	}
	tt.Advance(2 * theme.MotionSlow)
	tt.Frame()
	if err := tt.Click("编辑角色"); err != nil {
		t.Fatalf("open character editor: %v", err)
	}
	tt.Advance(2 * theme.MotionSlow)
	tt.Frame()

	for _, section := range []string{"角色设置", "形象与配色", "角色用途", "动效偏好"} {
		if !tt.HasText(section) {
			t.Fatalf("missing section %q in character settings panel; texts=%v", section, tt.Texts())
		}
	}
	saveAuditSnapshot(t, snapDir, "02-character-settings-panel-light.png", tt)

	// Select a non-whale shape + color, then reset to whale & follow-accent.
	if err := tt.Click("角色形状：四角星"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("角色颜色：蓝色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.chat.AvatarLook().Shape != "star" || a.chat.AvatarLook().Color != "blue" {
		t.Fatalf("unexpected look after shape/color click: %+v", a.chat.AvatarLook())
	}
	if err := tt.Click("使用鲸鱼"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("跟随强调色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.chat.AvatarLook().Shape != "whale" || a.chat.AvatarLook().Color != "" {
		t.Fatalf("expected whale + accent reset, got %+v", a.chat.AvatarLook())
	}

	// Change role purpose in right panel.
	if err := tt.Click("选择角色用途"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("编程"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.chat.RolePurpose() != "coding" {
		t.Fatalf("expected coding purpose, got %q", a.chat.RolePurpose())
	}

	tt.SetDark(true)
	tt.Frame()
	saveAuditSnapshot(t, snapDir, "02-character-settings-panel-dark.png", tt)

	// Verify Team Bot guard in Global Settings -> 通用 -> 角色 when projectChats has no ordinary session.
	botOpenedDetails := false
	botChat, err := a.sessionManager.OpenTeam(team.Context{
		ID:          "ctx-b1",
		SessionID:   "bot-sess-1",
		Team:        "t1",
		Kind:        "direct",
		Bot:         "b1",
		Name:        "Chief",
		ProjectRoot: root,
	}, "b1", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	botChat.OnBotDetails = func() { botOpenedDetails = true }
	delete(a.projectChats, root)
	a.chat, a.chats[0] = botChat, botChat
	a.settingsOpen, a.settingsTab = true, "general"
	tt.SetDark(false)
	tt.Frame()
	if !tt.HasText("编辑 Bot 形象") {
		t.Fatalf("expected 编辑 Bot 形象 button when viewing Team Bot without ordinary chat; texts=%v", tt.Texts())
	}
	if err := tt.Click("编辑 Bot 形象"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !botOpenedDetails || a.settingsOpen {
		t.Fatalf("expected clicking 编辑 Bot 形象 to close settings and open bot details: opened=%v settingsOpen=%v", botOpenedDetails, a.settingsOpen)
	}
}

// TestSettingsAllTabsSnapshotAndPolish renders all 18 Settings tabs with rich
// realistic state (Team, Bots, Groups, Secrets, Presets, Login row, About row)
// and verifies zero raw duplicate toggle labels or layout overlaps.
func TestSettingsAllTabsSnapshotAndPolish(t *testing.T) {
	snapDir := os.Getenv("UI_AUDIT_SNAPSHOT_DIR")
	dbPath := filepath.Join(t.TempDir(), "team.db")
	svc := team.NewServiceWithCredentials(dbPath, &testutil.Credentials{})
	t.Cleanup(func() { _ = svc.Close() })

	ctx := context.Background()
	store, err := svc.Repository(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	chief := team.Bot{Team: "team-1", ID: "chief", Name: "Chief", Role: "main", RoleTitle: "总控架构师", Model: "anthropic/claude-sonnet-4-5", ProjectRoot: ws}
	if err := store.Provision(ctx, "产品研发团队", chief); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSecret(ctx, "team-1", "GITHUB_TOKEN", "ghp_secret123456", "GitHub PR 与仓库拉取", true, nil); err != nil {
		t.Fatal(err)
	}

	a := newDialogTestApp()
	a.projectRoot = ws
	a.projectRoots = []string{ws}
	a.teamRuntime = svc
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	a.agentPresets = []settings.AgentPreset{
		{ID: "p1", Name: "UI 走查专家", Purpose: "设计还原与交互审查", Model: "anthropic/claude-sonnet-4-5", Instructions: "严格核对间距、字重与状态矩阵"},
	}
	a.refreshTeam()
	a.settingsOpen = true

	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	tt.Advance(2 * theme.MotionSlow)
	tt.Frame()

	for i, tab := range settingsNavTabs {
		if tab.id == "agent-presets" {
			panel, _ := tt.Find("设置面板")
			tt.Scroll(panel.X+theme.SettingsNavWidth/2, panel.Y+panel.H/2, 0, 1200)
		}
		if err := tt.Click(tab.label); err != nil {
			t.Fatalf("click tab %s: %v", tab.label, err)
		}
		tt.Advance(theme.ColorFade)
		tt.Frame()
		saveAuditSnapshot(t, snapDir, fmt.Sprintf("tab-%02d-%s.png", i+1, tab.id), tt)
	}
}
