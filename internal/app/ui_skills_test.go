package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
	"sable/internal/theme"
)

func skillsTestApp(t *testing.T) *App {
	t.Helper()
	return newDialogTestApp()
}
func TestSkillsInstallControls(t *testing.T) {
	a := skillsTestApp(t)
	tt := foundationTester(a, 740, 700, a.skillsSettings)
	tt.Frame()
	if _, ok := tt.Find("skill-source"); ok {
		t.Fatal("import form should start closed")
	}
	connectorClick(t, tt, "skill-import")
	connectorClick(t, tt, "skill-install")
	if a.skillDraft.err != "请输入本地目录或 SKILL.md URL" {
		t.Fatalf("validation missing: %q", a.skillDraft.err)
	}
	connectorClick(t, tt, "skill-source")
	tt.Type("/fixture/skill")
	connectorClick(t, tt, "skill-install")
	if a.skillDraft.err != "sidecar 未连接" || a.skillDraft.source != "/fixture/skill" {
		t.Fatal("failed import lost draft")
	}
	connectorClick(t, tt, "skill-cancel")
	connectorClick(t, tt, "导入技能")
	if a.skillDraft.source != "/fixture/skill" {
		t.Fatal("cancel lost import path")
	}
}
func TestSkillsNewValidationCancelAndBusy(t *testing.T) {
	a := skillsTestApp(t)
	tt := foundationTester(a, 740, 800, a.skillsSettings)
	connectorClick(t, tt, "skill-add")
	connectorClick(t, tt, "能力类型")
	connectorClick(t, tt, "技能")
	connectorClick(t, tt, "skill-save")
	if a.skillUI.err != "请输入技能名字" {
		t.Fatal("missing name validation")
	}
	foundationRect(t, tt, "技能编辑错误")
	connectorClick(t, tt, "skill-name")
	tt.Type("fixture")
	connectorClick(t, tt, "skill-save")
	if a.skillUI.err != "请输入用途说明，否则 Agent 无法加载技能" {
		t.Fatal("missing description accepted")
	}
	connectorClick(t, tt, "skill-description")
	tt.Type("A usable description")
	connectorClick(t, tt, "skill-save")
	if a.skillUI.err != "请输入技能说明" {
		t.Fatal("missing content validation")
	}
	connectorClick(t, tt, "skill-content")
	tt.Type("preserved instructions")
	connectorClick(t, tt, "skill-save")
	if a.skillUI.err != "sidecar 未连接" || a.skillUI.content != "preserved instructions" {
		t.Fatal("failed save lost draft")
	}
	a.skillDraft.busy = true
	tt.Frame()
	connectorClick(t, tt, "skill-name")
	tt.Type("MUTATION")
	connectorClick(t, tt, "skill-content")
	tt.Type("MUTATION")
	connectorClick(t, tt, "取消")
	if a.skillUI.name != "fixture" || a.skillUI.content != "preserved instructions" || a.skillUI.mode != "new" {
		t.Fatal("busy form changed")
	}
	a.skillDraft.busy = false
	tt.Frame()
	connectorClick(t, tt, "取消")
	connectorClick(t, tt, "添加能力")
	connectorClick(t, tt, "能力类型")
	connectorClick(t, tt, "技能")
	if a.skillUI.name != "" || a.skillUI.content != "" {
		t.Fatal("new form reused abandoned content")
	}
}
func TestSkillsSameNameScopesAndReadFailure(t *testing.T) {
	a := skillsTestApp(t)
	a.agentSkills = []protocol.SkillInfo{{ID: "same", Name: "Same", Source: "global", Path: "/global/SKILL.md"}, {ID: "same", Name: "Same", Source: "project", Path: "/project/SKILL.md.disabled"}}
	tt := foundationTester(a, 740, 800, a.skillsSettings)
	connectorClick(t, tt, "skill-edit-project-same")
	if a.skillUI.scope != 1 || a.skillUI.id != "same" || a.skillUI.err != "sidecar 未连接" {
		t.Fatal("wrong skill selected or read error suppressed")
	}
	connectorClick(t, tt, "skill-save")
	if a.skillUI.mode != "edit" {
		t.Fatal("unread skill saved")
	}
	connectorClick(t, tt, "取消")
	connectorClick(t, tt, "skill-edit-global-same")
	if a.skillUI.scope != 0 {
		t.Fatal("scope identity collision")
	}
}
func TestSkillsFormPreview(t *testing.T) {
	dir := os.Getenv("CAPABILITY_AUDIT_DIR")
	if dir == "" {
		t.Skip("preview opt in")
	}
	for _, dark := range []bool{false, true} {
		a := skillsTestApp(t)
		a.beginSkill("new")
		a.skillUI.name, a.skillUI.description, a.skillUI.content = "release-review", "检查发布说明与测试覆盖", "# 发布检查\n\n阅读变更记录，列出尚未验证的行为。"
		a.settingsOpen, a.settingsTab = true, "capabilities"
		tt := ui.NewTester(a.view, 1320, 860)
		if dark {
			tt.SetDark(true)
		}
		tt.Frame()
		tt.Advance(theme.ColorFade)
		tt.Frame()
		writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("capability-skill-%v.png", dark)), tt.Image())
	}
}

func TestSkillsLateReadAndSaveResults(t *testing.T) {
	a := skillsTestApp(t)
	a.beginSkill("edit")
	epoch, root := a.skillUI.epoch, a.projectRoot
	tt := foundationTester(a, 740, 800, a.skillsSettings)
	connectorClick(t, tt, "取消")
	doc := protocol.SkillDocument{Skill: protocol.SkillInfo{ID: "same", Name: "Saved", Source: "project", Path: "/p/SKILL.md"}, Content: "server content", Revision: "revision"}
	a.finishSkillRead(epoch, root, doc, nil)
	if a.skillUI.mode != "" || a.skillUI.content != "" {
		t.Fatal("cancelled read reopened or changed the form")
	}
	a.beginSkill("new")
	a.skillUI.content = "unsaved content"
	epoch = a.skillUI.epoch
	a.finishSkillSave(epoch, root, protocol.SkillDocument{}, fmt.Errorf("external conflict"))
	if a.skillUI.content != "unsaved content" || a.skillUI.err != "external conflict" || a.skillDraft.busy {
		t.Fatal("save error lost draft or locked controls")
	}
	a.agentSkills = []protocol.SkillInfo{{ID: "same", Name: "Global", Source: "global"}, {ID: "same", Name: "Old", Source: "project"}}
	a.finishSkillSave(epoch, root, doc, nil)
	if len(a.agentSkills) != 2 || a.agentSkills[0].Name != "Global" || a.agentSkills[1].Name != "Saved" || a.skillUI.mode != "" {
		t.Fatal("success updated wrong scope or left editor open")
	}
	a.beginSkill("edit")
	epoch = a.skillUI.epoch
	a.projectRoot = "/another-project"
	a.finishSkillRead(epoch, root, doc, nil)
	if a.skillUI.content != "" {
		t.Fatal("old project response applied")
	}
}

func TestSkillsProjectSwitchInvalidatesCacheAndDraft(t *testing.T) {
	a := skillsTestApp(t)
	a.projectRoot = "/first"
	a.beginSkill("import")
	a.skillDraft.source = "/fixture/skill"
	a.agentSkills = []protocol.SkillInfo{{ID: "same", Source: "global"}, {ID: "same", Source: "project"}}
	epoch := a.skillUI.epoch
	a.projectRoot = "/second"
	a.invalidateProjectSkills()
	if len(a.agentSkills) != 1 || a.agentSkills[0].Source != "global" || a.skillUI.epoch == epoch {
		t.Fatal("project cache or in-flight identity survived switch")
	}
	a.installSkill()
	if a.skillDraft.err != "项目已切换，请重新打开技能表单" || a.skillDraft.source != "/fixture/skill" {
		t.Fatal("old project draft targeted a new project")
	}
}

func TestSkillsDefaultReadOnlyAndCustomDeleteFlow(t *testing.T) {
	a := skillsTestApp(t)
	a.agentSkills = []protocol.SkillInfo{
		{ID: "sable-coach", Name: "sable-coach", Description: "Built-in coach", Source: "default", IsDefault: true, IsCore: true, Enabled: true},
		{ID: "custom-skill", Name: "Custom Skill", Description: "Editable custom skill", Source: "global", Enabled: true},
	}
	tt := foundationTester(a, 740, 800, a.skillsSettings)

	// Default skill opens read-only: scope shows built-in, save & delete are absent, description ignores edits.
	connectorClick(t, tt, "skill-edit-default-sable-coach")
	if !tt.HasText("内置（只读）") {
		t.Fatal("expected built-in read-only scope label")
	}
	if _, ok := tt.Find("skill-save"); ok {
		t.Fatal("default skill must not expose save button")
	}
	if _, ok := tt.Find("skill-delete"); ok {
		t.Fatal("default skill must not expose delete button")
	}
	connectorClick(t, tt, "skill-description")
	tt.Type("MUTATE")
	if a.skillUI.description != "sable-coach" && a.skillUI.description != "Built-in coach" {
		t.Fatalf("read-only description changed: %q", a.skillUI.description)
	}
	a.saveSkill()
	if a.skillUI.err != "内置或核心受保护技能只读，无法修改" {
		t.Fatalf("expected save guard error, got %q", a.skillUI.err)
	}
	connectorClick(t, tt, "skill-cancel")
	if a.skillUI.mode != "" {
		t.Fatal("close button did not close read-only skill form")
	}

	// Custom skill supports reversible two-step delete confirmation and finishSkillDelete cleanup.
	connectorClick(t, tt, "skill-edit-global-custom-skill")
	if _, ok := tt.Find("skill-delete"); !ok {
		t.Fatal("custom skill must expose delete button")
	}
	connectorClick(t, tt, "skill-delete")
	if !a.skillUI.confirmDelete {
		t.Fatal("expected confirmDelete state")
	}
	connectorClick(t, tt, "skill-delete-cancel")
	if a.skillUI.confirmDelete {
		t.Fatal("expected confirmDelete to reset on cancel")
	}
	epoch := a.skillUI.epoch
	a.finishSkillDelete(epoch, a.projectRoot, "global", "custom-skill", nil)
	if a.skillUI.mode != "" || len(a.agentSkills) != 1 || a.agentSkills[0].ID != "sable-coach" {
		t.Fatalf("delete completion failed: mode=%q skills=%+v", a.skillUI.mode, a.agentSkills)
	}
}
