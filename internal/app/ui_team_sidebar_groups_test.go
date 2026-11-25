package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

func TestTeamSidebarGroupsNavigateAndKeepDrafts(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a := groupConversationTestApp(t)
			u := &a.teamUI
			u.groupDraft = team.Group{Team: u.teamID, ID: "second", Name: "Second group", Admin: u.actor, Members: u.groups[0].Members}
			u.groupMode = "create"
			a.saveTeamGroup()
			// Keep both rows on screen to exercise their actual pointer and keyboard actions.
			u.bots = nil
			tt := foundationTester(a, int(theme.SidebarMinWidth), 580, a.teamSidebar)
			tt.SetDark(dark)
			tt.Frame()
			scheduleClick(t, tt, "群聊 Message group")
			if u.groupOpen != "messages" || a.nav != "team" {
				t.Fatal("sidebar did not open group")
			}
			a.groupComposer().text = "first draft"
			// Refresh restores roster; this isolated surface only needs the group rows.
			u.bots = nil
			tt.Frame()
			scheduleClick(t, tt, "群聊 Second group")
			if u.groupOpen != "second" || a.groupComposer().text != "" {
				t.Fatal("group switch leaked draft")
			}
			a.groupComposer().text = "second draft"
			u.bots = nil
			tt.Frame()
			scheduleClick(t, tt, "群聊 Message group")
			if a.groupComposer().text != "first draft" {
				t.Fatal("first draft lost")
			}
			u.bots = nil
			tt.Frame()
			if !tt.Focused("群聊 Message group") {
				t.Fatal("activation lost native focus")
			}
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			if !tt.Focused("群聊 Second group") {
				t.Fatal("group row is not keyboard reachable")
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if u.groupOpen != "second" || a.groupComposer().text != "second draft" {
				t.Fatal("keyboard navigation lost group draft")
			}
		})
	}
}

func TestTeamSidebarGroupsBusyAndBoundedScroll(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := &App{}
		a.teamUI.teamID = "t"
		a.teamUI.busy = true
		for i := 0; i < 30; i++ {
			a.teamUI.groups = append(a.teamUI.groups, team.Group{Team: "t", ID: fmt.Sprint(i), Name: fmt.Sprintf("Group %02d", i), Members: []string{"one", "two"}})
		}
		tt := foundationTester(a, int(theme.SidebarMinWidth), 580, func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() { a.teamSidebar(c); ui.Button(c, "footer").Label("footer") })
		})
		tt.SetDark(dark)
		tt.Frame()
		scheduleClick(t, tt, "群聊 Group 00")
		if a.teamUI.groupOpen != "" {
			t.Fatal("busy row navigated")
		}
		footer := foundationRect(t, tt, "footer")
		if footer.Y > theme.SidebarSearchHeight/2+theme.Space2 {
			t.Fatalf("groups exceeded sidebar budget: %+v", footer)
		}
		tt.Scroll(theme.SidebarMinWidth/2, theme.Space5, 0, 10000)
		tt.Frame()
		last := foundationRect(t, tt, "群聊 Group 29")
		foundationInside(t, last, theme.SidebarMinWidth, theme.SidebarSearchHeight/2)
		if got := foundationRect(t, tt, "footer"); got != footer {
			t.Fatalf("scroll moved footer: %+v -> %+v", footer, got)
		}
	}
}

func TestTeamSidebarGroupsReuseScopedActivity(t *testing.T) {
	a := groupConversationTestApp(t)
	u := &a.teamUI
	u.groupOpen = "messages"
	a.nav = "team"
	u.groupUnresolvedOwner = u.teamID + "\x00messages"
	u.groupUnresolved = []team.GroupDelivery{{Team: u.teamID, Bot: u.bots[0].ID, Context: "context", Run: "run", State: "interrupted"}}
	tt := foundationTester(a, int(theme.SidebarMinWidth), 580, a.teamSidebar)
	tt.Frame()
	if !tt.HasText("3 位成员 · 结果待确认") {
		t.Fatal("group row did not project scoped unresolved activity")
	}
	// An unrelated group's retained activity must not be attributed to this row.
	u.groupOpen = "other"
	tt.Frame()
	if tt.HasText("3 位成员 · 结果待确认") {
		t.Fatal("another group's activity leaked into sidebar")
	}
}

func TestTeamSidebarGroupsFullSidebarRetainsFooter(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupConversationTestApp(t)
		for i := 0; i < 30; i++ {
			g := a.teamUI.groups[0]
			g.ID = fmt.Sprint(i)
			g.Name = fmt.Sprintf("Additional group %02d", i)
			a.teamUI.groups = append(a.teamUI.groups, g)
		}
		a.frame.width = theme.SidebarMinWidth
		tt := ui.NewTester(a.view, 1000, 580)
		tt.SetDark(dark)
		tt.Frame()
		for _, label := range []string{"打开设置", "Agent 状态"} {
			foundationInside(t, foundationRect(t, tt, label), theme.SidebarMinWidth, 580)
		}
		first := foundationRect(t, tt, "Bot "+a.teamUI.bots[0].Name)
		tt.Scroll(first.X+first.W/2, first.Y+first.H/2, 0, 10000)
		tt.Frame()
		last := foundationRect(t, tt, "群聊 Additional group 29")
		foundationInside(t, last, theme.SidebarMinWidth, 580)
		footer := foundationRect(t, tt, "打开设置")
		if last.Y+last.H > footer.Y {
			t.Fatal("group list overlaps fixed footer")
		}
	}
}

// Exercise the production directory rows in a bounded viewport.
func (a *App) teamSidebar(c *ui.Context) {
	signals := a.teamBotSignals()
	ui.Scroll(c.Key("team-sidebar")).FillWidth().MaxHeight(theme.SidebarSearchHeight / 2).Shrink(0).Children(func() {
		for _, b := range a.teamUI.bots {
			a.sidebarBotRow(c, "bot-"+b.ID, b, signals)
		}
		for _, g := range a.teamUI.groups {
			if g.Team == a.teamUI.teamID {
				a.sidebarGroupRow(c, "group-"+g.ID, g)
			}
		}
	})
}
