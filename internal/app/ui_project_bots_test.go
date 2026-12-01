package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/team"
	"sable/internal/theme"
)

func TestProjectBotPickerAndIndependentConversation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a := groupTestApp(t)
			root, err := filepath.EvalSymlinks(a.projectRoot)
			if err != nil {
				t.Fatal(err)
			}
			a.projectRoot, a.projectRoots = root, []string{root}
			a.sessionManager = chat.NewManager(nil, a.newChat, nil)
			a.sessionManager.OnSelect = a.showManagedSession
			a.projectChats = map[string]*chat.Chat{}
			t.Cleanup(a.sessionManager.Close)
			a.openProject(root)
			tt := ui.NewTester(a.view, 1000, 850)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("新建项目会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.Focused("为新会话引用 Bot") {
				t.Fatal("empty project menu did not focus its reference action")
			}
			if err := tt.Click("为新会话引用 Bot"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.projectPage.picker || a.projectPage.newOpen || !tt.Focused("选择项目 Bot Main") {
				t.Fatal("empty project menu did not open the focused Bot picker")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.projectPage.picker || !tt.Focused("引用项目 Bot") {
				t.Fatal("Escape did not return to the reference entry")
			}
			if err := tt.Click("引用项目 Bot"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("选择项目 Bot Research"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.projectPage.picker || len(a.projectPage.bots) != 0 || !tt.Focused("引用项目 Bot") {
				t.Fatal("Escape applied the draft")
			}
			if err := tt.Click("引用项目 Bot"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("选择项目 Bot Research"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("取消选择项目 Bot"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.projectPage.picker || len(a.projectPage.bots) != 0 {
				t.Fatal("Cancel applied the draft")
			}
			if err := tt.Click("引用项目 Bot"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("选择项目 Bot Research"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("应用项目 Bot"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(a.projectPage.bots) != 1 || a.projectPage.bots[0].Name != "Research" {
				t.Fatalf("reference not saved: %+v %s", a.projectPage.bots, a.projectPage.err)
			}
			if dir := os.Getenv("PROJECT_BOT_SNAPSHOT_DIR"); dir != "" {
				writeBotIdentityPNG(t, filepath.Join(dir, map[bool]string{false: "project-bots-light.png", true: "project-bots-dark.png"}[dark]), tt.Image())
			}
			if err := tt.Click("开始会话 Research"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.nav != "chat" || !a.chat.IsProjectConversation() || a.chat.ProjectRoot() != root {
				t.Fatal("project Bot did not open a project-bound context")
			}
			id := a.chat.TeamContextID()
			a.openProject(root)
			tt.Frame()
			if err := tt.Click("新建项目会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("项目新会话 Bot Research"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			second := a.chat.TeamContextID()
			if a.nav != "chat" || second == id || second == "" {
				t.Fatal("new project chat reused an existing context")
			}
			a.openProject(root)
			tt.Frame()
			if dir := os.Getenv("PROJECT_BOT_SNAPSHOT_DIR"); dir != "" {
				writeBotIdentityPNG(t, filepath.Join(dir, map[bool]string{false: "project-sessions-light.png", true: "project-sessions-dark.png"}[dark]), tt.Image())
			}
			if err := tt.Click("引用项目 Bot"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("选择项目 Bot Research"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("应用项目 Bot"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			store, err := a.teamRuntime.Repository(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			contexts, err := store.ProjectContexts(context.Background(), a.teamUI.teamID, a.teamUI.actor, root)
			if err != nil || len(contexts) != 2 || contexts[0].ID != second || contexts[1].ID != id {
				t.Fatalf("unlink lost history: %+v %v", contexts, err)
			}
			if _, ok := tt.Find("项目 Bot 会话 " + id); !ok {
				t.Fatal("unlinked conversation is not available")
			}
			if row, ok := tt.Find("项目 Bot 会话 " + id); !ok || row.W < 400 {
				t.Fatalf("project conversation did not provide a full-width entry: %+v", row)
			}
			if err := tt.Click("项目 Bot 会话 " + id); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.nav != "chat" || a.chat.TeamContextID() != id {
				t.Fatal("project conversation row did not reopen its history")
			}
			a.openProject(root)
			tt.Frame()
			if err := tt.Click("项目侧栏 Bot 会话 " + id); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.nav != "chat" || a.chat.TeamContextID() != id {
				t.Fatal("unlinked history did not reopen")
			}
		})
	}
}

func TestProjectHeadingLongPathFitsNarrowWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		root := filepath.Join(a.projectRoot, strings.Repeat("long-project-name-", 8))
		a.projectRoots = []string{root}
		a.openProject(root)
		tt := ui.NewTester(a.view, 700, 700)
		tt.SetDark(dark)
		tt.Frame()
		assertInsideViewport(t, tt, "项目路径 "+root, 700, 700)
		assertInsideViewport(t, tt, "引用项目 Bot", 700, 700)
		if _, ok := tt.Access("项目路径 " + root); !ok {
			t.Fatal("the complete project path is not accessible")
		}
	}
}

func TestEmptyProjectBotPickerCanCloseWithKeyboard(t *testing.T) {
	a := groupTestApp(t)
	a.teamUI.bots = nil
	a.openProject(a.projectRoot)
	tt := ui.NewTester(a.view, 1000, 850)
	tt.Frame()
	if err := tt.Click("新建项目会话"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("为新会话引用 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("暂无可引用的 Bot") || !tt.Focused("取消选择项目 Bot") {
		t.Fatal("empty picker did not provide a focused way out")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.projectPage.picker || !tt.Focused("引用项目 Bot") {
		t.Fatal("Escape did not close the empty picker and return focus")
	}
}

func TestProjectLoadFailureCannotReplaceBotReferences(t *testing.T) {
	a := groupTestApp(t)
	root, linked := a.projectRoot, a.teamUI.bots[1]
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetProjectBots(context.Background(), linked.Team, a.teamUI.actor, root, nil, []string{linked.ID}); err != nil {
		t.Fatal(err)
	}
	working := a.teamRuntime
	failed := team.NewService(filepath.Join(t.TempDir(), "closed.db"))
	if err := failed.Close(); err != nil {
		t.Fatal(err)
	}
	a.teamRuntime = failed
	a.openProject(root)
	tt := ui.NewTester(a.view, 1000, 850)
	tt.Frame()
	if a.projectPage.loaded || a.projectPage.err == "" {
		t.Fatal("failed project read did not remain in an error state")
	}
	for _, label := range []string{"引用项目 Bot", "新建项目会话"} {
		item, ok := tt.Access(label)
		if !ok || !item.Disabled {
			t.Fatalf("%s was available after a failed read: %+v", label, item)
		}
	}
	a.openProjectBotPicker()
	if a.projectPage.picker {
		t.Fatal("failed read allowed opening the reference picker")
	}
	a.teamRuntime = working
	if err := tt.Click("重新读取项目"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("引用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	item, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, "选择项目 Bot "+linked.Name)
	if !ok || !item.Checked {
		t.Fatal("retry did not restore the existing Bot reference")
	}
	if bots, err := store.ProjectBots(context.Background(), linked.Team, a.teamUI.actor, root); err != nil || len(bots) != 1 || bots[0].ID != linked.ID {
		t.Fatalf("failed read changed saved references: %+v %v", bots, err)
	}
}

func TestProjectBotSaveFailureCanDismissAndRetry(t *testing.T) {
	a := groupTestApp(t)
	root, linked := a.projectRoot, a.teamUI.bots[1]
	a.openProject(root)
	tt := ui.NewTester(a.view, 1000, 850)
	tt.Frame()
	if err := tt.Click("引用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("选择项目 Bot " + linked.Name); err != nil {
		t.Fatal(err)
	}
	working := a.teamRuntime
	failed := team.NewService(filepath.Join(t.TempDir(), "closed.db"))
	if err := failed.Close(); err != nil {
		t.Fatal(err)
	}
	a.teamRuntime = failed
	if err := tt.Click("应用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.projectPage.picker || a.projectPage.err == "" || !a.projectPage.loaded {
		t.Fatal("save failure did not preserve the loaded project and show an error")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.projectPage.picker || !tt.Focused("引用项目 Bot") {
		t.Fatal("Escape did not return focus after a failed save")
	}
	a.teamRuntime = working
	if err := tt.Click("引用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.projectPage.err != "" {
		t.Fatal("reopening retained a stale save error")
	}
	if err := tt.Click("选择项目 Bot " + linked.Name); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("应用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	store, err := working.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if bots, err := store.ProjectBots(context.Background(), linked.Team, a.teamUI.actor, root); err != nil || len(bots) != 1 || bots[0].ID != linked.ID {
		t.Fatalf("retry did not save the reference: %+v %v", bots, err)
	}
}

func TestProjectBotSaveCommittedButReloadFailed(t *testing.T) {
	for _, dismissed := range []bool{false, true} {
		t.Run(fmt.Sprint(dismissed), func(t *testing.T) {
			a := groupTestApp(t)
			root, linked := a.projectRoot, a.teamUI.bots[1]
			previous := a.teamUI.bots[0]
			store, err := a.teamRuntime.Repository(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if err := store.SetProjectBots(context.Background(), linked.Team, a.teamUI.actor, root, nil, []string{previous.ID}); err != nil {
				t.Fatal(err)
			}
			a.openProject(root)
			tt := ui.NewTester(a.view, 1000, 850)
			tt.Frame()
			if err := tt.Click("引用项目 Bot"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("选择项目 Bot " + linked.Name); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("选择项目 Bot " + previous.Name); err != nil {
				t.Fatal(err)
			}
			if err := store.SetProjectBots(context.Background(), linked.Team, a.teamUI.actor, root, []string{previous.ID}, []string{linked.ID}); err != nil {
				t.Fatal(err)
			}
			a.projectPage.saving = true
			tt.Frame()
			if dismissed {
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				if err := tt.Click("搜索会话"); err != nil {
					t.Fatal(err)
				}
			}
			a.finishProjectBotsSave(nil, true, errors.New("刷新失败"))
			tt.Frame()
			if a.projectPage.loaded || a.projectPage.picker || !tt.HasText("引用已保存，但刷新失败，请重新读取项目：刷新失败") {
				t.Fatal("committed save with failed read did not require a reload")
			}
			if _, ok := tt.Find("开始会话 " + previous.Name); ok {
				t.Fatal("old reference remained actionable after the refresh failed")
			}
			if dismissed && !tt.Focused("搜索会话") || !dismissed && !tt.Focused("重新读取项目") {
				t.Fatal("reload failure moved focus incorrectly")
			}
			if err := tt.Click("重新读取项目"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("引用项目 Bot"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			item, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, "选择项目 Bot "+linked.Name)
			if !ok || !item.Checked {
				t.Fatal("reload did not recover the committed selection")
			}
		})
	}
}

func TestProjectNewConversationMenuSupportsManyBots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a := groupTestApp(t)
			a.projectPage.loaded = true
			for i := 0; i < 12; i++ {
				name := fmt.Sprintf("Bot %02d", i)
				if i == 11 {
					name += strings.Repeat(" 长名称", 12)
				}
				a.projectPage.bots = append(a.projectPage.bots, team.Bot{ID: fmt.Sprintf("bot-%02d", i), Team: a.teamUI.teamID, Name: name, RoleTitle: "研究与分析"})
			}
			tt := ui.NewTester(func(c *ui.Context) {
				a.pal = theme.PaletteFor(c.Theme())
				ui.Column(c).Fill().Padding(theme.Space4).Children(func() { a.projectNewConversation(c) })
			}, 420, 700)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("新建项目会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.Focused("项目新会话 Bot Bot 00") || !tt.HasText("研究与分析") {
				t.Fatal("Bot identity or initial focus missing")
			}
			for i := 0; i < 11; i++ {
				tt.Key(0, ui.KeyDown)
				tt.Frame()
			}
			last := "项目新会话 Bot " + a.projectPage.bots[11].Name
			if !tt.Focused(last) {
				t.Fatal("keyboard navigation did not reach the final Bot")
			}
			if item, ok := tt.AccessByRole(ui.RoleMenuItem, last); !ok || item.Description != "研究与分析" {
				t.Fatalf("Bot role is not accessible: %+v", item)
			}
			if dir := os.Getenv("PROJECT_BOT_SNAPSHOT_DIR"); dir != "" {
				tt.Advance(theme.ColorFade * 4)
				tt.Frame()
				writeBotIdentityPNG(t, filepath.Join(dir, map[bool]string{false: "project-new-menu-light.png", true: "project-new-menu-dark.png"}[dark]), tt.Image())
			}
			assertInsideViewport(t, tt, last, 420, 700)
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.projectPage.newOpen || !tt.Focused("新建项目会话") {
				t.Fatal("Escape did not return focus to the new conversation entry")
			}
		})
	}
}

func TestProjectBotReferenceMenuSupportsManyBots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a := groupTestApp(t)
			a.projectPage.loaded, a.projectPage.teamID, a.projectPage.actor = true, a.teamUI.teamID, a.teamUI.actor
			a.teamUI.bots = nil
			for i := 0; i < 12; i++ {
				a.teamUI.bots = append(a.teamUI.bots, team.Bot{ID: fmt.Sprintf("bot-%02d", i), Team: a.teamUI.teamID, Name: fmt.Sprintf("Bot %02d", i), RoleTitle: "研究与分析"})
			}
			tt := ui.NewTester(func(c *ui.Context) {
				a.pal = theme.PaletteFor(c.Theme())
				ui.Column(c).Fill().Padding(theme.Space4).Children(func() { a.projectBotPicker(c) })
			}, 420, 700)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("引用项目 Bot"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.Focused("选择项目 Bot Bot 00") || !tt.HasText("选择要在此项目中使用的 Bot；已有会话不受影响。") {
				t.Fatal("reference menu did not show its explanation or focus the first Bot")
			}
			for i := 0; i < 11; i++ {
				tt.Key(0, ui.KeyDown)
				tt.Frame()
			}
			label := "选择项目 Bot Bot 11"
			if !tt.Focused(label) {
				t.Fatal("keyboard navigation did not reach the final Bot")
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			item, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, label)
			if !ok || !item.Checked || item.Description != "研究与分析" {
				t.Fatalf("keyboard selection or role missing: %+v", item)
			}
			if dir := os.Getenv("PROJECT_BOT_SNAPSHOT_DIR"); dir != "" {
				tt.Advance(theme.ColorFade * 4)
				tt.Frame()
				writeBotIdentityPNG(t, filepath.Join(dir, map[bool]string{false: "project-reference-menu-light.png", true: "project-reference-menu-dark.png"}[dark]), tt.Image())
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.projectPage.picker || !tt.Focused("引用项目 Bot") || len(a.projectPage.bots) != 0 {
				t.Fatal("Escape applied the selection or lost focus")
			}
		})
	}
}

func TestProjectPickerCanRemoveHiddenBotReference(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	a.projectRoots = []string{root}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	linked, unrelated := a.teamUI.bots[1], a.teamUI.bots[2]
	if err := store.SetProjectBots(context.Background(), linked.Team, a.teamUI.actor, root, nil, []string{linked.ID}); err != nil {
		t.Fatal(err)
	}
	binding, err := store.CreateProjectContext(context.Background(), linked.Team, a.teamUI.actor, root, linked.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, bot := range []team.Bot{linked, unrelated} {
		if err := store.SetBotFlags(context.Background(), bot.Team, bot.ID, false, true, ""); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTeam()
	a.openProject(root)
	tt := ui.NewTester(a.view, 1000, 850)
	tt.Frame()
	if err := tt.Click("引用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	label := "选择项目 Bot " + linked.Name
	row, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, label)
	if !ok || !row.Checked || row.Description != "已隐藏，仍被此项目引用" || !tt.HasText(linked.Name+"（已隐藏）") {
		t.Fatalf("hidden reference not visible: %+v", row)
	}
	if _, ok := tt.Find("选择项目 Bot " + unrelated.Name); ok {
		t.Fatal("unrelated hidden Bot appeared as a new option")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if row, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, label); !ok || row.Checked {
		t.Fatal("deselected hidden Bot disappeared before apply")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("取消选择项目 Bot"); err != nil {
		t.Fatal(err)
	}
	if bots, err := store.ProjectBots(context.Background(), linked.Team, a.teamUI.actor, root); err != nil || len(bots) != 1 {
		t.Fatalf("cancel changed references: %+v %v", bots, err)
	}
	if err := tt.Click("引用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("应用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if bots, err := store.ProjectBots(context.Background(), linked.Team, a.teamUI.actor, root); err != nil || len(bots) != 0 {
		t.Fatalf("reference not removed: %+v %v", bots, err)
	}
	if _, err := store.ContextBinding(context.Background(), linked.Team, a.teamUI.actor, binding.ID); err != nil {
		t.Fatalf("removing reference deleted its history: %v", err)
	}
	if err := tt.Click("引用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find(label); ok {
		t.Fatal("unlinked hidden Bot remained available as a new reference")
	}
}

func TestProjectBotPickerEscapeWhileSaving(t *testing.T) {
	a := groupTestApp(t)
	a.openProject(a.projectRoot)
	tt := ui.NewTester(a.view, 1000, 850)
	tt.Frame()
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	if err := tt.Click("引用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("选择项目 Bot Research"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("应用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.projectPage.saving || len(jobs) != 1 {
		t.Fatal("save did not remain pending")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.projectPage.picker || !tt.Focused("引用项目 Bot") {
		t.Fatal("Escape did not close the pending picker and return focus")
	}
	if err := tt.Click("引用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	if a.projectPage.picker {
		t.Fatal("picker reopened while its previous save was pending")
	}
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	jobs[0]()
	tt.Frame()
	if a.projectPage.saving || a.projectPage.focus || a.projectPage.picker || !tt.Focused("搜索会话") || len(a.projectPage.bots) != 1 || a.projectPage.bots[0].Name != "Research" {
		t.Fatalf("late save did not settle without reclaiming focus: %+v", a.projectPage)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click("引用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	row, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, "选择项目 Bot Research")
	if !ok || !row.Checked {
		t.Fatal("reopened picker did not show the saved selection")
	}
}

func TestProjectBotPickerRejectsExternalChangeAndReloads(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	a.openProject(root)
	tt := ui.NewTester(a.view, 1000, 850)
	tt.Frame()
	if err := tt.Click("引用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("选择项目 Bot Research"); err != nil {
		t.Fatal(err)
	}
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetProjectBots(context.Background(), a.teamUI.teamID, a.teamUI.actor, root, nil, []string{a.teamUI.bots[0].ID}); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("应用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.projectPage.loaded || a.projectPage.picker || !tt.HasText("项目 Bot 引用已更改，请重新读取后再选择。") || !tt.Focused("重新读取项目") {
		t.Fatalf("conflict did not expose a focused reload: loaded=%v picker=%v err=%q focus=%v texts=%v", a.projectPage.loaded, a.projectPage.picker, a.projectPage.err, tt.Focused("重新读取项目"), tt.Texts())
	}
	if err := tt.Click("重新读取项目"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.projectPage.bots) != 1 || a.projectPage.bots[0].ID != a.teamUI.bots[0].ID {
		t.Fatalf("reload lost the other window's choice: %+v", a.projectPage.bots)
	}
}

func TestProjectBotSaveCompletesAfterLeavingAndReturning(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(fmt.Sprint(conflict), func(t *testing.T) {
			a := groupTestApp(t)
			root, other := a.projectRoot, t.TempDir()
			a.projectRoots = []string{root, other}
			a.openProject(root)
			tt := ui.NewTester(a.view, 1000, 850)
			tt.Frame()
			var jobs []func()
			a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
			for _, label := range []string{"引用项目 Bot", "选择项目 Bot Research", "应用项目 Bot"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			if len(jobs) != 1 {
				t.Fatalf("expected pending save, got %d jobs", len(jobs))
			}
			if conflict {
				store, err := a.teamRuntime.Repository(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				if err := store.SetProjectBots(context.Background(), a.teamUI.teamID, a.teamUI.actor, root, nil, []string{a.teamUI.bots[0].ID}); err != nil {
					t.Fatal(err)
				}
			}
			a.teamUI.work = func(fn func()) { fn() }
			a.openProject(other)
			tt.Frame()
			a.openProject(root)
			tt.Frame()
			jobs[0]()
			tt.Frame()
			if conflict {
				if !strings.Contains(a.actionError, "保存项目 Bot 引用失败") || !a.projectPage.loaded || len(a.projectPage.bots) != 1 || a.projectPage.bots[0].ID != a.teamUI.bots[0].ID {
					t.Fatal("late failed save hid the error or changed the current selection")
				}
			} else {
				if a.projectPage.loaded || !tt.HasText("项目 Bot 引用已更改，请重新读取后再选择。") {
					t.Fatal("late successful save left a stale project view")
				}
				if err := tt.Click("重新读取项目"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if len(a.projectPage.bots) != 1 || a.projectPage.bots[0].Name != "Research" {
					t.Fatal("reloading did not show the saved reference")
				}
			}
		})
	}
}

func TestProjectBotReferenceReuseAcrossProjectsInUI(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		rootA, err := filepath.EvalSymlinks(a.projectRoot)
		if err != nil {
			t.Fatal(err)
		}
		rootB, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		a.projectRoot, a.projectRoots = rootA, []string{rootA, rootB}
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		a.sessionManager.OnSelect = a.showManagedSession
		a.projectChats = map[string]*chat.Chat{}
		t.Cleanup(a.sessionManager.Close)
		a.openProject(rootA)
		tt := ui.NewTester(a.view, 1000, 850)
		tt.SetDark(dark)
		tt.Frame()
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		}
		link := func() { click("引用项目 Bot"); click("选择项目 Bot Research"); click("应用项目 Bot") }
		link()
		click("开始会话 Research")
		contextA := a.chat.TeamContextID()
		if contextA == "" || a.chat.ProjectRoot() != rootA {
			t.Fatal("first project context missing")
		}
		a.openProject(rootB)
		tt.Frame()
		link()
		click("开始会话 Research")
		contextB := a.chat.TeamContextID()
		if contextB == "" || contextB == contextA || a.chat.ProjectRoot() != rootB {
			t.Fatal("project references did not create isolated contexts")
		}
		a.openProject(rootA)
		tt.Frame()
		link() // The checked Bot is removed only from project A.
		store, err := a.teamRuntime.Repository(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		botsA, errA := store.ProjectBots(context.Background(), a.teamUI.teamID, a.teamUI.actor, rootA)
		botsB, errB := store.ProjectBots(context.Background(), a.teamUI.teamID, a.teamUI.actor, rootB)
		if errA != nil || errB != nil || len(botsA) != 0 || len(botsB) != 1 || botsB[0].Name != "Research" {
			t.Fatalf("unlink leaked across projects: A=%+v B=%+v errors=%v/%v", botsA, botsB, errA, errB)
		}
		click("项目 Bot 会话 " + contextA)
		if a.chat.TeamContextID() != contextA {
			t.Fatal("unlink removed prior project conversation")
		}
		a.openProject(rootB)
		tt.Frame()
		click("项目 Bot 会话 " + contextB)
		if a.chat.TeamContextID() != contextB {
			t.Fatal("other project conversation was lost")
		}
	}
}
