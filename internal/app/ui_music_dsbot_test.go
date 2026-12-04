package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/services/settings"
	"sable/internal/team"
	"sable/internal/theme"
)

func TestSettingsCrossSectionLiveSearch(t *testing.T) {
	a := newDialogTestApp()
	a.settingsOpen = true
	a.settingsTab = "general"
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()

	if err := tt.Click("搜索设置"); err != nil {
		t.Fatalf("focus settings search: %v", err)
	}
	tt.Type("secret")
	tt.Frame()
	if results := a.findSettings("secret"); len(results) != 1 || results[0].tab.id != "secrets" || tt.HasText("默认模型") {
		t.Fatalf("settings search did not filter to secrets section (query=%q, texts=%v)", a.settingsQuery, tt.Texts())
	}

	if err := tt.Click("清除设置搜索"); err != nil {
		t.Fatalf("clear settings search: %v", err)
	}
	tt.Frame()
	if a.settingsQuery != "" || !tt.HasText("默认模型") {
		t.Fatal("clearing settings search did not restore active general tab")
	}

	if err := tt.Click("搜索设置"); err != nil {
		t.Fatal(err)
	}
	tt.Type("zzz_nonexistent_setting_xyz")
	tt.Frame()
	if !tt.HasText("未找到匹配的设置项") {
		t.Fatal("missing empty state for unmatched settings query")
	}
}

func TestAgentPresetsCRUDPersists(t *testing.T) {
	a := newDialogTestApp()
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	a.settingsOpen = true
	a.settingsTab = "agent-presets"
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()

	if err := tt.Click("新建预设"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	drawer := foundationRect(t, tt, "Agent 预设配置")
	if drawer.X < 500 || drawer.X+drawer.W < 1160 {
		t.Fatalf("preset editor is not a right drawer: %+v", drawer)
	}
	if err := tt.Click("预设名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("架构评审员")
	if err := tt.Click("预设职责头衔"); err != nil {
		t.Fatal(err)
	}
	tt.Type("首席架构师")
	if err := tt.Click("保存预设"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if len(a.agentPresets) != 1 || a.agentPresets[0].Name != "架构评审员" || a.agentPresets[0].Purpose != "首席架构师" {
		t.Fatalf("unexpected in-memory presets: %+v", a.agentPresets)
	}
	saved, err := a.settingsStore.Load()
	if err != nil || len(saved.AgentPresets) != 1 || saved.AgentPresets[0].Name != "架构评审员" {
		t.Fatalf("persisted presets = %+v, err = %v", saved.AgentPresets, err)
	}

	if err := tt.Click("删除预设 架构评审员"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.agentPresets) != 1 {
		t.Fatal("first click removed a preset before confirmation")
	}
	if err := tt.Click("取消删除预设 架构评审员"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("删除预设 架构评审员"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认删除预设 架构评审员"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.agentPresets) != 0 {
		t.Fatalf("preset not deleted: %+v", a.agentPresets)
	}
}

func TestInlineSecretRequestCardAndSettingsVault(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	ctx := context.Background()
	store, err := a.teamRuntime.Repository(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bot := a.teamUI.bots[0]
	direct, err := store.DirectContext(ctx, bot.Team, bot.ID, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	req, err := store.CreateSecretRequest(ctx, bot.Team, bot.ID, direct.ID, "github_token", "拉取私有仓库 PR")
	if err != nil {
		t.Fatal(err)
	}
	a.refreshTeam()
	a.openTeamBot(bot)

	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()

	if !tt.HasText("请求密钥 · $PILOT_SECRET_GITHUB_TOKEN") || !tt.HasText("拉取私有仓库 PR") {
		t.Fatalf("inline secret request card not shown in Bot chat (texts=%v)", tt.Texts())
	}
	if err := tt.Click("secret-value-" + req.ID); err != nil {
		t.Fatal(err)
	}
	tt.Type("ghp_super_secret_token_999")
	tt.Frame()
	if err := tt.Click("secret-approve-" + req.ID); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	pending, err := store.PendingSecretRequests(ctx, bot.Team, direct.ID)
	if err != nil || len(pending) != 0 {
		t.Fatalf("expected resolved secret request, got %+v (err=%v)", pending, err)
	}
	secrets, err := store.Secrets(ctx, bot.Team)
	if err != nil || len(secrets) != 1 || secrets[0].Name != "GITHUB_TOKEN" {
		t.Fatalf("saved secrets = %+v, err = %v", secrets, err)
	}
}

func TestMusicUISnapshotGallery(t *testing.T) {
	dir := os.Getenv("MUSIC_UI_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := groupTestApp(t)
	a.projectRoot = "/Users/pilot/mygo-workspace"
	a.projectRoots = []string{"/Users/pilot/mygo-workspace", "/Users/pilot/design-system"}
	a.sidecarState = statusOnline
	a.chat.AttachClient(nil, a.projectRoot, &sidebarFixtureClient{})
	ctx := context.Background()
	store, _ := a.teamRuntime.Repository(ctx)
	_ = store.CreateGroup(ctx, a.teamUI.actor, team.Group{
		Team:    a.teamUI.teamID,
		ID:      "design-sync",
		Name:    "UI 架构评审群",
		Admin:   a.teamUI.bots[0].ID,
		Members: []string{a.teamUI.bots[0].ID, a.teamUI.bots[1].ID},
		Mode:    "everyone",
		Notice:  "全员对齐 Apple Music 视觉规范与 Pi Agent 工具边界。",
		Pinned:  true,
	})
	_ = store.SetBotFlags(ctx, a.teamUI.teamID, a.teamUI.bots[0].ID, true, false, "")
	a.refreshTeam()

	for _, dark := range []bool{false, true} {
		mode := map[bool]string{false: "light", true: "dark"}[dark]
		a.nav = "chat"
		a.settingsOpen = false
		a.accountOpen = false
		tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
		tt.SetVibrancy(false)
		tt.SetDark(dark)
		tt.Frame()
		writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("01-main-chat-%s.png", mode)), tt.Image())

		a.accountOpen = true
		tt.Frame()
		writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("02-account-menu-%s.png", mode)), tt.Image())
		a.accountOpen = false

		a.settingsOpen = true
		a.settingsTab = "general"
		a.settingsQuery = ""
		tt.Frame()
		tt.Advance(2 * theme.MotionSlow)
		tt.Frame()
		writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("03-settings-general-%s.png", mode)), tt.Image())

		a.settingsQuery = "密钥"
		tt.Frame()
		writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("04-settings-search-%s.png", mode)), tt.Image())
		a.settingsQuery = ""
		a.settingsOpen = false

		a.showTeamGroup("design-sync")
		a.refreshTeam()
		tt.Frame()
		writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("05-group-chat-%s.png", mode)), tt.Image())
	}
}

func TestBotSessionSettingsPrivateToggleAndSecretsLink(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.teamUI.draft.ProjectRoot = filepath.Join(t.TempDir(), "main-bot")
	a.saveTeamBot()

	a.newTeamBot(false)
	a.teamUI.draft.Name = "Researcher"
	a.teamUI.draft.ProjectRoot = filepath.Join(t.TempDir(), "private-researcher")
	a.saveTeamBot()

	var member team.Bot
	for _, b := range a.teamUI.bots {
		if b.Role == "member" {
			member = b
		}
	}
	if member.ID == "" {
		t.Fatal("expected member bot")
	}

	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(member)
	tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, 1400, 1400)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "编辑 Bot 配置")
	if _, ok := tt.Find("切换私密 Bot"); !ok {
		t.Fatal("expected 切换私密 Bot switch in Bot session settings")
	}
	scheduleClick(t, tt, "切换私密 Bot")
	scheduleClick(t, tt, "保存 Bot 配置")

	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	updated, err := store.Bot(context.Background(), member.Team, member.ID)
	if err != nil || !updated.Private {
		t.Fatalf("expected saved Bot Private=true, got %+v (err=%v)", updated, err)
	}

	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "管理团队密钥库")
	if !a.settingsOpen || a.settingsTab != "secrets" {
		t.Fatalf("expected secrets settings tab open, got open=%v tab=%q", a.settingsOpen, a.settingsTab)
	}
}

func TestExistingSecretDirectGrantAndGroupMentionKeys(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.teamUI.draft.Name = "Chief"
	a.teamUI.draft.ProjectRoot = filepath.Join(t.TempDir(), "chief")
	a.saveTeamBot()

	a.newTeamBot(false)
	a.teamUI.draft.Name = "Coder"
	a.teamUI.draft.ProjectRoot = filepath.Join(t.TempDir(), "coder")
	a.saveTeamBot()

	var chief, coder team.Bot
	for _, b := range a.teamUI.bots {
		if b.Role == "main" {
			chief = b
		} else {
			coder = b
		}
	}
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Save secret scoped ONLY to Chief first.
	if err := store.SaveSecret(context.Background(), chief.Team, "GITHUB_TOKEN", "ghp_existing_val_12345", "PR access", false, []string{chief.ID}); err != nil {
		t.Fatal(err)
	}
	coderCtx, err := store.DirectContext(context.Background(), coder.Team, chief.ID, coder.ID)
	if err != nil {
		t.Fatal(err)
	}
	req, err := store.CreateSecretRequest(context.Background(), coder.Team, coder.ID, coderCtx.ID, "GITHUB_TOKEN", "Need PR access")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateGroup(context.Background(), chief.ID, team.Group{
		Team: chief.Team, ID: "grp1", Name: "DevSync", Admin: chief.ID,
		Members: []string{chief.ID, coder.ID}, Mode: "admin",
	}); err != nil {
		t.Fatal(err)
	}

	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(coder)
	a.refreshTeam()

	tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, 1400, 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	// 1-click grant without re-entering the existing secret value!
	scheduleClick(t, tt, "secret-approve-"+req.ID)
	secrets, err := store.Secrets(context.Background(), chief.Team)
	if err != nil || len(secrets) != 1 || len(secrets[0].BotIDs) != 2 {
		t.Fatalf("expected both Chief and Coder authorized, got %+v (err=%v)", secrets, err)
	}

	// Group chat @mention keyboard navigation (Down -> Chief, Down -> Coder, Enter selects Coder without premature submit).
	a.showTeamGroup("grp1")
	a.refreshTeam()
	tt.Frame()
	scheduleClick(t, tt, "群消息输入")
	tt.Type("@")
	tt.Frame()
	tt.Key(0, ui.KeyDown) // all -> Chief
	tt.Key(0, ui.KeyDown) // Chief -> Coder
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	posts, err := store.GroupPosts(context.Background(), chief.Team, chief.ID, "grp1", 10)
	if err != nil || len(posts) != 0 {
		t.Fatalf("Enter on @mention popup must complete mention instead of posting prematurely: posts=%+v err=%v", posts, err)
	}
	if d := a.groupComposer(); d.text != "" || len(d.mentions) != 1 || d.mentions[0].Bot != coder.ID {
		t.Fatalf("expected an independent Coder token, got %q %+v", d.text, d.mentions)
	}
}

func TestSecretSettingsCreateUpdateAndDeleteConfirm(t *testing.T) {
	a := groupTestApp(t)
	a.settingsOpen, a.settingsTab = true, "secrets"
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	scheduleClick(t, tt, "新建密钥")
	drawer := foundationRect(t, tt, "新建密钥配置")
	if drawer.X < 500 || drawer.X+drawer.W < 1160 {
		t.Fatalf("new secret is not in a right drawer: %+v", drawer)
	}
	scheduleClick(t, tt, "密钥名称")
	tt.Type("WORK_TOKEN")
	scheduleClick(t, tt, "密钥值")
	tt.Type("first-value")
	scheduleClick(t, tt, "保存密钥")
	if a.secretForm.open || a.teamUI.err != "" || len(a.teamUI.secrets) != 1 {
		t.Fatal("secret was not saved", a.teamUI.err)
	}
	scheduleClick(t, tt, "更新密钥 WORK_TOKEN")
	foundationRect(t, tt, "更新密钥")
	scheduleClick(t, tt, "密钥值")
	tt.Type("discarded-value")
	scheduleClick(t, tt, "取消密钥编辑")
	if a.secretForm.open || a.secretForm.value != "" {
		t.Fatal("cancel retained the secret draft")
	}
	scheduleClick(t, tt, "更新密钥 WORK_TOKEN")
	scheduleClick(t, tt, "密钥值")
	tt.Type("updated-value")
	scheduleClick(t, tt, "密钥用途")
	tt.Type("Updated purpose")
	scheduleClick(t, tt, "保存密钥")
	if a.secretForm.open || a.teamUI.err != "" || a.teamUI.secrets[0].Purpose != "Updated purpose" {
		t.Fatal("secret update was not saved", a.teamUI.err)
	}
	scheduleClick(t, tt, "删除密钥 WORK_TOKEN")
	if len(a.teamUI.secrets) != 1 {
		t.Fatal("secret deleted before confirmation")
	}
	scheduleClick(t, tt, "取消删除密钥 WORK_TOKEN")
	if len(a.teamUI.secrets) != 1 {
		t.Fatal("cancel deleted secret")
	}
	scheduleClick(t, tt, "删除密钥 WORK_TOKEN")
	scheduleClick(t, tt, "确认删除密钥 WORK_TOKEN")
	if a.teamUI.err != "" || len(a.teamUI.secrets) != 0 {
		t.Fatal("confirmed secret deletion failed", a.teamUI.err)
	}
}

func TestPrivateArchiveReleaseRequiresConfirmation(t *testing.T) {
	a := groupTestApp(t)
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bot := team.Bot{Team: a.teamUI.teamID, ID: "private-confirm", Name: "Private archive", Role: "member", Private: true, ProjectRoot: t.TempDir()}
	if err := store.CreateBot(context.Background(), a.teamUI.actor, bot); err != nil {
		t.Fatal(err)
	}
	bot, err = store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteBot(context.Background(), bot.Team, a.teamUI.actor, bot.ID, bot.Revision); err != nil {
		t.Fatal(err)
	}
	a.refreshTeam()
	a.settingsOpen, a.settingsTab = true, "bots"
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	scheduleClick(t, tt, "释放隔离保护 Private archive")
	if len(a.teamUI.privateArchives) != 1 {
		t.Fatal("release occurred before confirmation")
	}
	scheduleClick(t, tt, "取消释放隔离保护")
	if len(a.teamUI.privateArchives) != 1 {
		t.Fatal("cancel released protection")
	}
	scheduleClick(t, tt, "释放隔离保护 Private archive")
	scheduleClick(t, tt, "确认释放隔离保护")
	if a.teamUI.err != "" || len(a.teamUI.privateArchives) != 0 {
		t.Fatal("release failed", a.teamUI.err)
	}
}
