package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/team"
	"sable/internal/theme"
)

func TestSidebarProjectDisclosureKeepsSelection(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a := newDialogTestApp()
			root, other := t.TempDir(), t.TempDir()
			a.projectRoot, a.projectRoots = root, []string{root, other}
			a.chat.AttachClient(nil, root, &sidebarFixtureClient{})
			tt := ui.NewTester(a.view, 1000, 700)
			tt.SetDark(dark)
			tt.Frame()
			if dir := os.Getenv("PROJECT_SIDEBAR_SNAPSHOT_DIR"); dir != "" {
				writeBotIdentityPNG(t, filepath.Join(dir, map[bool]string{false: "projects-light.png", true: "projects-dark.png"}[dark]), tt.Image())
			}
			if _, ok := tt.Find("会话 代码审查"); !ok {
				t.Fatal("active project was not expanded")
			}
			if err := tt.Click("收起项目 " + root); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, ok := tt.Find("会话 代码审查"); ok {
				t.Fatal("project did not collapse")
			}
			item, ok := tt.Access("项目 " + root)
			if !ok || !item.Checked {
				t.Fatal("collapsing the project lost its selection")
			}
			if err := tt.Click("展开项目 " + root); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, ok := tt.Find("会话 代码审查"); !ok {
				t.Fatal("project did not reopen")
			}
		})
	}
}

func TestProjectDetailAndSessionReturn(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a := newDialogTestApp()
			a.chat.OnProjectOpen = a.openProject
			root := t.TempDir()
			a.projectRoot, a.projectRoots = root, []string{root}
			a.chat.AttachClient(nil, root, &sidebarFixtureClient{})
			tt := ui.NewTester(a.view, 1000, 700)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("项目 " + root); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.nav != "project" || a.projectDetailRoot != root {
				t.Fatal("project row did not open its details")
			}
			if row, ok := tt.Access("项目 " + root); !ok || !row.Checked {
				t.Fatal("project detail did not select its project")
			}
			if row, ok := tt.Access("会话 界面设计"); !ok || row.Checked {
				t.Fatal("project detail left the previous conversation selected")
			}
			if dir := os.Getenv("PROJECT_SIDEBAR_SNAPSHOT_DIR"); dir != "" {
				writeBotIdentityPNG(t, filepath.Join(dir, map[bool]string{false: "project-page-light.png", true: "project-page-dark.png"}[dark]), tt.Image())
			}
			if _, ok := tt.Find("项目详情"); !ok {
				t.Fatal("project page missing")
			}
			if _, ok := tt.Find("会话 代码审查"); !ok {
				t.Fatal("project conversation missing")
			}
			if err := tt.Click("会话 代码审查"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.nav != "chat" || a.chat.SessionID() != "code" {
				t.Fatal("project conversation did not open")
			}
			if err := tt.Click("返回所属项目 " + root); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.nav != "project" || a.projectDetailRoot != root {
				t.Fatal("conversation project link lost its project")
			}
		})
	}
}

func TestMoveRevealRespectsDestinationAndCurrentPage(t *testing.T) {
	a := newDialogTestApp()
	root, destination, other := t.TempDir(), t.TempDir(), t.TempDir()
	a.projectRoots = []string{root, destination, other}
	a.chat = a.newChat()
	a.nav = "chat"
	a.sessionsCollapsed = true
	if origin := a.chat.OnSessionMoveReveal(root, destination, "session", "project-"+root, false); origin != "project-"+destination {
		t.Fatalf("destination origin %q", origin)
	}
	if a.projectCollapsed[destination] || !a.projectCollapsed[other] || a.sidebarReveal != "session:session" {
		t.Fatal("destination was not revealed without opening unrelated projects")
	}
	if origin := a.chat.OnSessionMoveReveal(destination, "", "session", "project-"+destination, false); origin != "project-" || a.sessionsCollapsed {
		t.Fatal("independent conversations were not revealed")
	}
	a.nav, a.projectDetailRoot = "project", root
	if origin := a.chat.OnSessionMoveReveal(root, destination, "session", "project-page", false); origin != "project-"+destination {
		t.Fatalf("project page destination: %q", origin)
	}
	a.projectDetailRoot = other
	a.sidebarReveal = ""
	if origin := a.chat.OnSessionMoveReveal(root, destination, "session", "project-page", false); origin != "" || a.sidebarReveal != "" {
		t.Fatal("late move stole focus after leaving the project")
	}
}

func TestPinRevealRespectsFilterAndCurrentPage(t *testing.T) {
	a := newDialogTestApp()
	root := t.TempDir()
	a.projectRoots = []string{root}
	a.chat = a.newChat()
	a.nav = "chat"
	a.sidebarSessionStatus = "archived"
	if origin := a.chat.OnSessionPinReveal(root, "session", "pinned", false); origin != "" || !a.sidebarDisplayRefocus || a.sidebarSessionStatus != "archived" {
		t.Fatal("unpin did not preserve the filter and return focus to display settings")
	}
	a.sidebarDisplayRefocus = false
	a.sidebarSessionStatus = "active"
	if origin := a.chat.OnSessionPinReveal(root, "session", "pinned", false); origin != "project-"+root || a.projectCollapsed[root] {
		t.Fatal("unpin did not reveal the destination project")
	}
	a.nav, a.projectDetailRoot = "project", root
	if origin := a.chat.OnSessionPinReveal(root, "session", "project-page", true); origin != "project-page-pinned" {
		t.Fatal("pin did not retain focus in project details")
	}
	if origin := a.chat.OnSessionPinReveal(root, "session", "project-page-pinned", false); origin != "project-page" {
		t.Fatal("unpin did not retain focus in project details")
	}
}

func TestArchiveRevealRespectsFilterAndCurrentPage(t *testing.T) {
	a := newDialogTestApp()
	root := t.TempDir()
	a.projectRoots = []string{root}
	a.chat = a.newChat()
	a.nav = "chat"
	a.sidebarSessionStatus = "active"
	if got := a.chat.OnSessionArchiveReveal(root, "session", "pinned", true); got != "" || !a.sidebarDisplayRefocus {
		t.Fatal("archive did not return focus to display settings when the row is hidden")
	}
	a.sidebarDisplayRefocus = false
	a.sidebarSessionStatus = "archived"
	if got := a.chat.OnSessionArchiveReveal(root, "session", "project-"+root, false); got != "" || !a.sidebarDisplayRefocus {
		t.Fatal("restore did not return focus to display settings when the row is hidden")
	}
	a.sidebarDisplayRefocus = false
	a.sidebarSessionStatus = "all"
	a.nav, a.projectDetailRoot = "project", root
	if got := a.chat.OnSessionArchiveReveal(root, "session", "pinned", true); got != "project-"+root || a.projectCollapsed[root] {
		t.Fatal("pinned archive did not reveal its project while on the project page")
	}
	if got := a.chat.OnSessionArchiveReveal(root, "session", "project-page", true); got != "" || !a.projectPage.newFocus {
		t.Fatal("project detail archive did not return focus to new session")
	}
}

func TestSidebarPinnedProjectBotShowsGroupEmptyState(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, independent := range []bool{false, true} {
			a := groupTestApp(t)
			root := a.projectRoot
			a.projectRoots = []string{root}
			binding := team.Context{ID: "pinned-context", Team: a.teamUI.teamID, Name: "Research", ProjectRoot: root}
			state := &projectSidebarState{teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true,
				contexts: []team.Context{binding}, known: map[string]bool{binding.ID: true}, pinned: map[string]bool{binding.ID: true}}
			group := root
			if independent {
				group = ""
				state.groups = map[string]string{binding.ID: ""}
			}
			a.projectSidebar = map[string]*projectSidebarState{root: state}
			filter := "active"
			tt := ui.NewTester(func(c *ui.Context) {
				a.pal = theme.PaletteFor(c.Theme())
				ui.Column(c).Fill().Children(func() {
					visible, pinned := a.sidebarProjectBotPresence(group, filter)
					a.chat.SidebarProjectSessionsWithOther(c, group, "", filter, visible, pinned)
					a.sidebarGroupedProjectBotSessions(c, group)
				})
			}, 320, 580)
			tt.SetDark(dark)
			tt.Frame()
			if !tt.HasText("会话已置顶") {
				t.Fatal("pinned Bot session left its group blank")
			}
			filter, a.sidebarSessionStatus = "archived", "archived"
			tt.Frame()
			if !tt.HasText("会话已置顶") {
				t.Fatal("archived filter lost the pinned indicator")
			}
			state.pinned[binding.ID] = false
			state.archived = map[string]bool{binding.ID: true}
			tt.Frame()
			if tt.HasText("会话已置顶") {
				t.Fatal("archived session still appeared pinned")
			}
			if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); !ok {
				t.Fatal("archive filter hid the archived Bot session")
			}
		}
	}
}
