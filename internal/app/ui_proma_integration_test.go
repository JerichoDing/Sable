package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/orchestration/collab"
	"sable/internal/protocol"
	"sable/internal/theme"
	"sable/internal/vault"
)

func TestVaultDualHostDefaultReadOnlyAndInaccessiblePrompt(t *testing.T) {
	vaultDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(vaultDir, ".obsidian"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultDir, "Welcome.md"), []byte("# Welcome\nSee [[Guide#Setup]]"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newDialogTestApp()
	a.vaultDataDir = t.TempDir()
	q := &memoryAsyncQueue{}
	a.workspaceIOLaunch = q.launch
	t.Cleanup(func() { a.closeVaultServices() })

	svc, _ := a.vaultHost()
	if svc == nil {
		t.Fatal("expected vault service")
	}
	if _, _, err := svc.Configure(vault.VaultConfig{RootPath: vaultDir, DisplayName: "Test Vault"}); err != nil {
		t.Fatalf("Configure failed: %v", err)
	}
	a.vaultUI.loaded = true
	a.refreshVaultAll()
	q.deliverBatch(t)

	// Host #1: standalone Vault page renders default read-only badge & file tree.
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		a.vaultView(c)
	}, 960, 680)
	tt.Frame()
	if !tt.HasText("只读（默认）") {
		t.Fatal("standalone vault view missing default read-only badge")
	}

	// Host #2: Conversation Dock Vault tab renders the same active vault.
	dockTT := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		a.conversationVaultView(c)
	}, 520, 680)
	dockTT.Frame()
	if !dockTT.HasText("只读（默认）") {
		t.Fatal("conversation dock vault view missing default read-only badge")
	}

	// Inaccessible directory must surface a clear user-facing error banner.
	a.selectVaultCandidate(filepath.Join(t.TempDir(), "missing-vault"))
	q.deliverBatch(t)
	tt.Frame()
	if a.vaultUI.err == "" {
		t.Fatal("expected user-facing error for inaccessible vault path")
	}
	if _, ok := tt.Find("文档库提示"); !ok {
		t.Fatal("expected accessible error prompt for inaccessible vault")
	}
}

func TestSidebarCollabCollapsibleSubSessionTree(t *testing.T) {
	a := newDialogTestApp()
	a.collabChildren = map[string][]collab.Delegation{
		"parent-1": {
			{ID: "d-1", ParentSessionID: "parent-1", ChildSessionID: "child-1", Title: "调研浏览器架构", Role: "research", Status: collab.StatusRunning},
			{ID: "d-2", ParentSessionID: "parent-1", ChildSessionID: "child-2", Title: "核对安全边界", Role: "review", Status: collab.StatusCompleted},
		},
	}

	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ui.Column(c).Fill().Children(func() {
			a.renderSidebarCollabChildren(c, "parent-1")
		})
	}, 260, 420)
	tt.Frame()

	// Initially collapsed: child rows hidden, toggle visible.
	if _, ok := tt.Find("子会话 调研浏览器架构"); ok {
		t.Fatal("collab child should be collapsed initially")
	}
	if err := tt.Click("协作子会话 parent-1 (2)"); err != nil {
		t.Fatalf("click collab toggle failed: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("子会话 调研浏览器架构"); !ok {
		t.Fatal("expected expanded collab child row 1")
	}
	if _, ok := tt.Find("子会话 核对安全边界"); !ok {
		t.Fatal("expected expanded collab child row 2")
	}
}

func TestCoreSkillProtectionSkillMDDeleteGuardAndCLICards(t *testing.T) {
	a := newDialogTestApp()
	a.agentSkills = []protocol.SkillInfo{
		{ID: "sable-coach", Name: "sable-coach", Source: "default", IsCore: true, Enabled: true, Description: "核心教练"},
		{ID: "custom-helper", Name: "custom-helper", Source: "global", Enabled: true, Description: "自定义"},
	}
	a.cliLoaded = true
	a.cliIntegrations = []protocol.CLIIntegrationStatus{
		{ID: "gh", Name: "GitHub CLI", Command: "gh", Installed: true, Authenticated: true, Enabled: true, Version: "2.60.0"},
	}

	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ui.Column(c).Fill().Children(func() {
			a.capabilityList(c)
			a.cliSection(c)
		})
	}, 720, 640)
	tt.Frame()

	if !tt.HasText("受保护") {
		t.Fatal("core skill must display protected indicator")
	}
	if !tt.HasText("GitHub CLI") {
		t.Fatal("CLI CapabilityCard did not render")
	}

	// SKILL.md cannot be deleted at file-tree level.
	a.skillTree = skillTreeState{open: true, readOnly: false, scope: "global"}
	a.deleteSkillTreeFile("SKILL.md")
	if !strings.Contains(a.skillTree.err, "SKILL.md") {
		t.Fatalf("expected SKILL.md delete protection error, got %q", a.skillTree.err)
	}
}

func TestNewChatWiresQueueCollabMentionsAndSkillJump(t *testing.T) {
	a := newDialogTestApp()
	a.agentSkills = []protocol.SkillInfo{
		{ID: "writing-plans", Name: "writing-plans", Source: "default", IsCore: true, Enabled: true, Description: "规划文档"},
	}
	a.mcpConfig = []protocol.McpServerConfig{
		{Name: "github", Type: "http", URL: "https://example.com/mcp", Description: "GitHub MCP"},
	}

	ch := a.newChat()
	if ch.Queue == nil {
		t.Fatal("newChat must wire Go Deferred Queue")
	}
	if ch.LoadCollab == nil || ch.StopCollab == nil || ch.ReadCollabFull == nil || ch.RenderSessionChildren == nil {
		t.Fatal("newChat must wire Go collab hooks")
	}
	if opts := ch.SkillMentionsFor("plan"); len(opts) != 1 || opts[0].Token != "writing-plans" {
		t.Fatalf("unexpected skill mentions: %+v", opts)
	}
	if opts := ch.MCPMentionsFor("git"); len(opts) != 1 || opts[0].Token != "github" {
		t.Fatalf("unexpected MCP mentions: %+v", opts)
	}

	// Clicking a skill activation jumps to the Agent page.
	a.nav = "chat"
	ch.OnSkillActivationClick("writing-plans")
	if a.nav != "agent" {
		t.Fatalf("expected skill activation click to navigate to agent, got %q", a.nav)
	}
}
