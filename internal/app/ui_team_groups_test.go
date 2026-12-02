package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/protocol"
	"sable/internal/team"
)

func groupTestApp(t *testing.T) *App {
	t.Helper()
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	for _, name := range []string{"Research", "Writer"} {
		a.newTeamBot(false)
		a.teamUI.draft.Name = name
		a.saveTeamBot()
	}
	a.teamUI.tab = 1
	return a
}

func TestGroupListDistinguishesEmptyFromSearchNoResults(t *testing.T) {
	a := groupTestApp(t)
	a.nav, a.teamUI.tab = "team", 1
	tt := foundationTester(a, 800, 1000, a.teamView)
	tt.Frame()
	if !tt.HasText("还没有群聊。创建群聊时先选择 Admin，再添加其他成员。") || tt.HasText("没有匹配的群聊。") {
		t.Fatal("empty group list did not explain how to create one")
	}
	if _, ok := tt.Find("群聊列表"); ok {
		t.Fatal("empty group list left an empty bordered card")
	}
	scheduleClick(t, tt, "搜索群聊")
	tt.Type("不存在")
	tt.Frame()
	if !tt.HasText("没有匹配的群聊。") || tt.HasText("还没有群聊。创建群聊时先选择 Admin，再添加其他成员。") {
		t.Fatal("search no-result state claimed the roster was empty")
	}
}

func TestGroupSearchIMEKeepsExpandedGroupAndFocus(t *testing.T) {
	a := groupConversationTestApp(t)
	a.nav, a.teamUI.tab = "team", 1
	g := a.teamUI.groups[0]
	a.teamUI.groupExpanded = g.ID
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()
	scheduleClick(t, tt, "搜索群聊")
	tt.Compose("zhongwen", 8)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.teamUI.groupExpanded != g.ID || !tt.Focused("搜索群聊") {
		t.Fatal("IME Escape collapsed the group or moved focus")
	}
	tt.Compose("", 0)
	if a.teamUI.groupQuery != "" {
		t.Fatal("cancelled composition changed the group query")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.teamUI.groupExpanded != "" || !tt.Focused("查看群聊 "+g.Name) {
		t.Fatal("Escape after composition did not return to the group row")
	}
}

func TestReturnToGroupWaitsForTeamOperationAndClearsOtherRoutes(t *testing.T) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bot := a.teamUI.bots[0]
	binding, err := store.GroupContext(context.Background(), bot.Team, a.teamUI.actor, "messages", bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	view, err := a.sessionManager.OpenTeam(binding, a.teamUI.actor, team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	a.chat, a.chats[0], a.nav = view, view, "chat"
	a.teamUI.automationBot, a.teamUI.capabilityBot, a.teamUI.busy = "old-task", "old-capability", true
	a.openTeamGroupFromChat(binding)
	if a.nav != "chat" || a.teamUI.groupOpen != "" || a.teamUI.automationBot != "old-task" {
		t.Fatal("group route overwrote an in-flight operation")
	}
	a.teamUI.busy = false
	a.teamUI.groupPosts = []team.GroupPost{{Text: "another group's message"}}
	a.teamUI.goal = team.Goal{ID: "old-goal"}
	a.teamUI.goalOpen, a.teamUI.handoffOpen = true, true
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.openTeamGroupFromChat(binding)
	if a.nav != "team" || a.teamUI.groupOpen != "messages" || a.teamUI.automationBot != "" || a.teamUI.capabilityBot != "" || len(a.teamUI.groupPosts) != 0 || a.teamUI.goal.ID != "" || a.teamUI.goalOpen || a.teamUI.handoffOpen || len(jobs) != 1 {
		t.Fatal("group route did not clear the previous team subview")
	}
	tt := foundationTester(a, 1000, 900, a.teamView)
	tt.Frame()
	if tt.HasText("发送消息开始协作。未点名时交给 Admin；@all 点名全部当前成员。") {
		t.Fatal("loading group was presented as an empty conversation")
	}
	jobs[0]()
	if a.teamUI.err != "" {
		t.Fatal("group refresh failed", a.teamUI.err)
	}
}

func TestTeamGroupUICreateTransferFilterAndCancel(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		tt := foundationTester(a, 1000, 1100, a.teamView)
		tt.SetDark(dark)
		tt.Frame()
		scheduleClick(t, tt, "创建群聊")
		scheduleClick(t, tt, "编辑群名称")
		tt.Type("Research group")
		scheduleClick(t, tt, "群成员 Research")
		scheduleClick(t, tt, "群 Admin Research")
		scheduleClick(t, tt, "群成员 Main")
		// Admin remains checked and cannot be removed until responsibility moves.
		scheduleClick(t, tt, "群成员 Research")
		if len(a.teamUI.groupDraft.Members) != 1 {
			t.Fatal("Admin checkbox removed administrator")
		}
		scheduleClick(t, tt, "team-group-save")
		if len(a.teamUI.groups) != 0 {
			t.Fatal("saved one-member group")
		}
		scheduleClick(t, tt, "群成员 Writer")
		scheduleClick(t, tt, "team-group-save")
		if a.teamUI.err != "" || len(a.teamUI.groups) != 1 {
			t.Fatal(a.teamUI.err, a.teamUI.groups)
		}
		g := a.teamUI.groups[0]
		selectTeamGroupAction(t, a, tt, g.ID, "team-group-edit-")
		scheduleClick(t, tt, "群 Admin Writer")
		scheduleClick(t, tt, "群成员 Research")
		scheduleClick(t, tt, "群成员 Main")
		scheduleClick(t, tt, "team-group-save")
		updated := a.teamUI.groups[0]
		if updated.Revision != 2 || updated.Admin == g.Admin || slices.Contains(updated.Members, g.Admin) {
			t.Fatal("transfer not saved", updated)
		}
		selectTeamGroupAction(t, a, tt, g.ID, "team-group-edit-")
		scheduleClick(t, tt, "编辑群名称")
		tt.Type(" unsaved")
		scheduleClick(t, tt, "team-group-cancel")
		scheduleClick(t, tt, "放弃团队表单修改")
		if a.teamUI.groups[0].Name != g.Name {
			t.Fatal("cancel persisted")
		}
		scheduleClick(t, tt, "搜索群聊")
		tt.Type("missing")
		if _, ok := tt.Find("配置群 " + g.Name); ok {
			t.Fatal("group search ignored")
		}
	}
}

func TestTeamGroupUIConflictAndBusyKeepDraft(t *testing.T) {
	a := groupTestApp(t)
	u := &a.teamUI
	u.groupDraft = team.Group{Team: u.teamID, ID: "group", Name: "Group", Admin: u.bots[0].ID, Members: []string{u.bots[0].ID, u.bots[1].ID}}
	u.groupMode = "create"
	a.saveTeamGroup()
	g := u.groups[0]
	u.groupDraft = g
	u.groupDraft.Members = slices.Clone(g.Members)
	u.groupMode = "edit"
	u.groupDraft.Name = "Retained draft"
	s, _ := a.teamRuntime.Repository(context.Background())
	g.Name = "Concurrent change"
	if err := s.UpdateGroup(context.Background(), u.actor, g); err != nil {
		t.Fatal(err)
	}
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()
	var pending []func()
	u.work = func(fn func()) { pending = append(pending, fn) }
	scheduleClick(t, tt, "team-group-save")
	scheduleClick(t, tt, "team-group-save")
	if len(pending) != 1 || !u.busy {
		t.Fatal("duplicate save")
	}
	pending[0]()
	tt.Frame()
	if u.err == "" || u.groupMode != "edit" || u.groupDraft.Name != "Retained draft" {
		t.Fatal("conflict discarded draft")
	}
	if _, ok := tt.Find("团队操作错误"); !ok {
		t.Fatal("failure hidden")
	}
	scheduleClick(t, tt, "team-group-cancel")
	if u.err != "" || u.groupMode != "" {
		t.Fatal("discarded form error remained on group list")
	}
}

func TestTeamGroupUINarrowMemberScrollAndSaveReachable(t *testing.T) {
	a := groupTestApp(t)
	u := &a.teamUI
	u.groupMode = "create"
	u.groupDraft = team.Group{Team: u.teamID, ID: "group", Name: "Narrow", Admin: u.bots[0].ID, Members: []string{u.bots[0].ID, u.bots[1].ID}}
	// Native form is inside the page scroll, which must keep the footer usable.
	tt := foundationTester(a, 880, 580, a.teamView)
	tt.SetDark(true)
	tt.Frame()
	tt.Scroll(850, 540, 0, 2000)
	tt.Frame()
	foundationInside(t, foundationRect(t, tt, "team-group-save"), 880, 580)
	scheduleClick(t, tt, "team-group-save")
	if u.groupMode != "" || len(u.groups) != 1 {
		t.Fatal("narrow save inaccessible", u.err)
	}
	tt.Key(0, ui.KeyEscape)
}

// A3: the group form archives explicitly; pending work keeps the form open
// with the reason, and an archived group keeps its history.
func TestTeamGroupArchiveBlockedThenArchived(t *testing.T) {
	a := groupConversationTestApp(t)
	u := &a.teamUI
	g := u.groups[0]
	s, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rt := &historyResultRuntime{}
	host, err := a.teamRuntime.Attach(context.Background(), rt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PostGroup(context.Background(), g.Team, u.actor, g.ID, "keep", "keep this history"); err != nil {
		t.Fatal(err)
	}
	if _, err := host.DrainDeliveries(context.Background()); err != nil || len(rt.prompts) == 0 {
		t.Fatal("delivery did not start a run", err)
	}
	a.refreshTeam()
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()
	selectTeamGroupAction(t, a, tt, g.ID, "team-group-edit-")
	scheduleClick(t, tt, "team-group-archive")
	if u.groups[0].Hidden {
		t.Fatal("archive ran before confirmation")
	}
	scheduleClick(t, tt, "取消归档群聊")
	if u.groupMode != "edit" || u.groups[0].Hidden {
		t.Fatal("cancel changed the group")
	}
	scheduleClick(t, tt, "team-group-archive")
	scheduleClick(t, tt, "确认归档群聊")
	if u.err == "" || u.groupMode != "edit" || u.groups[0].Hidden {
		t.Fatalf("running member did not block archive: err=%q mode=%q", u.err, u.groupMode)
	}
	for _, pr := range rt.prompts {
		if err := host.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, SessionID: pr.SessionID, RunID: pr.RunID, Outcome: "succeeded"}); err != nil {
			t.Fatal(err)
		}
	}
	scheduleClick(t, tt, "team-group-archive")
	scheduleClick(t, tt, "确认归档群聊")
	if u.err != "" || u.groupMode != "" || !u.groups[0].Hidden || !strings.Contains(u.groupNotice, "已归档") {
		t.Fatalf("archive failed: err=%q notice=%q", u.err, u.groupNotice)
	}
	posts, err := s.GroupPosts(context.Background(), g.Team, u.actor, g.ID, 10)
	if err != nil || len(posts) != 1 {
		t.Fatal("archived group lost history", posts, err)
	}
}
