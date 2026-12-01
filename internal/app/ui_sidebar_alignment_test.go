package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sable/internal/chat"
	"sable/internal/protocol"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

func TestMusicSidebarGeometryAndRoutes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []float32{theme.SidebarMinWidth, theme.SidebarWidth, theme.SidebarMaxWidth} {
			t.Run(fmt.Sprintf("%v/%v", dark, width), func(t *testing.T) {
				a := newDialogTestApp()
				a.chat.AttachClient(nil, t.TempDir(), &sidebarFixtureClient{})
				a.frame.width = width
				tt := ui.NewTester(a.view, 1180, 580)
				tt.SetDark(dark)
				tt.Frame()
				switcher := foundationRect(t, tt, "切换工作区")
				tools := foundationRect(t, tt, "工作区工具")
				search := foundationRect(t, tt, "搜索会话")
				more := foundationRect(t, tt, "更多")
				if switcher.X+switcher.W > tools.X || switcher.Y+switcher.H > search.Y || search.Y+search.H > more.Y || tools.X+tools.W > width {
					t.Fatalf("sidebar vertical stack overlap: switcher=%+v tools=%+v search=%+v more=%+v", switcher, tools, search, more)
				}
				for _, label := range []string{"打开设置", "Agent 状态"} {
					r := foundationRect(t, tt, label)
					foundationInside(t, r, width, 580)
					if r.Y < 580-theme.ControlHeightAccount-theme.Space6 {
						t.Fatalf("footer drifted: %+v", r)
					}
				}
				scheduleClick(t, tt, "分区 工作台")
				if err := tt.Click("文件"); err != nil {
					t.Fatal(err)
				}
				if a.nav != "files" {
					t.Fatal("sidebar navItem failed")
				}
				if err := tt.Click("工作区工具"); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click("会话"); err != nil {
					t.Fatal(err)
				}
				if a.nav != "chat" {
					t.Fatal("chat navItem failed to return to chat")
				}
				if dir := os.Getenv("SIDEBAR_SNAPSHOT_DIR"); dir != "" && width == theme.SidebarWidth {
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("sidebar-full-%v.png", dark)), tt.Image())
				}
			})
		}
	}
}

func TestSidebarConversationTargetsReachableAtWindowMinimum(t *testing.T) {
	a := groupConversationTestApp(t)
	a.chat.AttachClient(nil, a.projectRoot, &sidebarFixtureClient{})
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = make(map[string]*chat.Chat)
	tt := ui.NewTester(a.view, theme.WindowMinWidth, theme.WindowMinHigh)
	tt.Frame()
	botLabel := "Bot " + a.teamUI.bots[0].Name
	bot := foundationRect(t, tt, botLabel)
	session := foundationRect(t, tt, "会话 代码审查")
	footer := foundationRect(t, tt, "Agent 状态")
	if bot.Y+bot.H > session.Y || session.Y+session.H > footer.Y {
		t.Fatalf("minimum-height targets overlap or fall below footer: bot=%+v session=%+v footer=%+v", bot, session, footer)
	}
	scheduleClick(t, tt, "会话 代码审查")
	if a.chat.SessionID() != "code" {
		t.Fatal("recent conversation could not be opened without scrolling")
	}
	scheduleClick(t, tt, botLabel)
	if row, ok := tt.Access(botLabel); !ok || !row.Checked || !a.chat.IsTeam() {
		t.Fatal("Bot could not be opened from the same viewport")
	}
	scheduleClick(t, tt, "工作区工具")
	scheduleClick(t, tt, "文件")
	if a.nav != "files" || !a.toolsExpanded {
		t.Fatal("workspace menu did not reveal the active file browser in the workbench")
	}
}

func TestLongBotListLeavesSessionVisibleAndRevealsSearchMatch(t *testing.T) {
	a := groupConversationTestApp(t)
	a.chat.AttachClient(nil, a.projectRoot, &sidebarFixtureClient{})
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = make(map[string]*chat.Chat)
	bots := a.teamUI.bots
	for i := range 50 {
		b := bots[0]
		b.ID = fmt.Sprintf("filler-%d", i)
		b.Name, b.Pinned = b.ID, i%2 == 0
		a.teamUI.bots = append(a.teamUI.bots, b)
	}
	// Put a real, openable Bot after both the pins and the filler rows.
	a.teamUI.bots = append(a.teamUI.bots[len(bots):], bots...)
	tt := ui.NewTester(a.view, theme.WindowMinWidth, theme.WindowMinHigh)
	tt.Frame()
	session := foundationRect(t, tt, "会话 代码审查")
	footer := foundationRect(t, tt, "Agent 状态")
	if session.Y+session.H > footer.Y || session.H == 0 {
		t.Fatalf("recent session below footer: session=%+v footer=%+v", session, footer)
	}
	scheduleClick(t, tt, "会话 代码审查")
	if a.chat.SessionID() != "code" {
		t.Fatal("long Bot list prevented opening a recent session")
	}
	scheduleClick(t, tt, "搜索会话")
	tt.Type("Research")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	bot := foundationRect(t, tt, "Bot Research")
	row, ok := tt.Access("Bot Research")
	if !ok || !row.Checked || bot.H <= 0 || bot.Y < foundationRect(t, tt, "搜索会话").Y || bot.Y+bot.H > session.Y {
		t.Fatalf("search failed to reveal selected Bot: rect=%+v session=%+v row=%+v", bot, session, row)
	}
}

func TestSidebarSearchRevealsSelectedSession(t *testing.T) {
	a := newDialogTestApp()
	a.chat.AttachClient(nil, t.TempDir(), &sidebarFixtureClient{})
	tt := ui.NewTester(a.view, 1180, 880)
	scheduleClick(t, tt, "分区 最近对话")
	scheduleClick(t, tt, "工作区工具")
	scheduleClick(t, tt, "文件")
	scheduleClick(t, tt, "搜索会话")
	tt.Type("代码审查")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	row, ok := tt.Access("会话 代码审查")
	if !ok || !row.Checked || a.chat.SessionID() != "code" || a.nav != "chat" {
		t.Fatalf("selected session not revealed: route=%s id=%s row=%+v", a.nav, a.chat.SessionID(), row)
	}
	scheduleClick(t, tt, "打开设置")
	if row, ok := tt.Access("会话 代码审查"); !ok || row.Checked {
		t.Fatal("hidden conversation remained selected on the settings page")
	}
	scheduleClick(t, tt, "会话 代码审查")
	if a.settingsOpen || a.nav != "chat" {
		t.Fatal("selecting the sidebar conversation did not leave settings")
	}
	scheduleClick(t, tt, "收起侧栏")
	scheduleClick(t, tt, "展开侧栏")
	if row, ok := tt.Access("会话 代码审查"); !ok || !row.Checked {
		t.Fatal("layout toggle lost the selected session")
	}
	scheduleClick(t, tt, "分区 最近对话")
	scheduleClick(t, tt, "新建会话")
	if row, ok := tt.Access("会话 界面设计"); !ok || !row.Checked {
		t.Fatal("creating a session from a folded section left its selection hidden")
	}
}

func TestSidebarNewSessionIsVisibleWhenSectionsAreCollapsed(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.sessionManager.OnSelect = a.showManagedSession
	a.projectChats = map[string]*chat.Chat{}
	old := a.sessionManager.Open(a.projectRoot, "existing", nil)
	a.chat, a.chats[0] = old, old
	a.sessionsCollapsed, a.botsCollapsed = true, true
	tt := ui.NewTester(a.view, 880, 680)
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("保留草稿")
	scheduleClick(t, tt, "新建会话")
	tt.Frame()
	if a.chat == old || a.chat.ActiveSessionGroup() != "" || a.sessionsCollapsed || !tt.Focused("消息输入") {
		t.Fatal("sidebar new session did not reveal an independent focused composer")
	}
	a.showManagedSession(a.chat, old)
	tt.Frame()
	if field, ok := tt.Access("消息输入"); !ok || field.Value != "保留草稿" {
		t.Fatalf("new session removed the previous draft: %+v", field)
	}
}

func TestNewSessionRevealsActiveRowFromArchiveFilter(t *testing.T) {
	for _, shortcut := range []bool{false, true} {
		t.Run(fmt.Sprint("shortcut=", shortcut), func(t *testing.T) {
			a := groupTestApp(t)
			a.sessionManager = chat.NewManager(nil, a.newChat, nil)
			t.Cleanup(a.sessionManager.Close)
			a.sessionManager.OnSelect = a.showManagedSession
			old := a.sessionManager.Open(a.projectRoot, "existing", nil)
			a.chat, a.chats[0] = old, old
			a.sidebarSessionStatus = "archived"
			tt := ui.NewTester(a.view, 880, 680)
			tt.Frame()
			if shortcut {
				tt.Key(ui.Cmd, ui.KeyN)
			} else if err := tt.Click("新建会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.chat == old || a.sidebarSessionStatus != "all" || !tt.Focused("消息输入") {
				t.Fatal("new session did not reveal an active focused conversation")
			}
			row, ok := tt.Access("会话 新会话")
			if !ok || !row.Checked {
				t.Fatal("new session selection was hidden by the archive filter")
			}
		})
	}
}

func TestSidebarSearchRevealsTeamSelection(t *testing.T) {
	for _, tc := range []struct{ query, row, section string }{
		{"Research", "Bot Research", "团队 Bot"},
		{"Message group", "群聊 Message group", "群聊"},
	} {
		t.Run(tc.section, func(t *testing.T) {
			a := groupConversationTestApp(t)
			a.sessionManager = chat.NewManager(nil, a.newChat, nil)
			t.Cleanup(a.sessionManager.Close)
			a.projectChats = make(map[string]*chat.Chat)
			tt := ui.NewTester(a.view, 1180, 960)
			scheduleClick(t, tt, "分区 "+tc.section)
			scheduleClick(t, tt, "搜索会话")
			tt.Type(tc.query)
			a.teamUI.busy = true
			tt.Frame()
			if row, ok := tt.Access(tc.query); !ok || !row.Disabled {
				t.Fatalf("busy result has no disabled feedback: %+v", row)
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			deepSearch, ok := tt.Access(fmt.Sprintf("搜索全部消息 “%s”", tc.query))
			if !ok || !deepSearch.Focused {
				t.Fatal("keyboard selection moved onto a busy result")
			}
			scheduleClick(t, tt, tc.query)
			if a.sidebarQuery != tc.query || len(a.searchHistory) != 0 {
				t.Fatal("busy result consumed the search")
			}
			a.teamUI.busy = false
			tt.Frame()
			scheduleClick(t, tt, tc.query)
			if row, ok := tt.Access(tc.row); !ok || !row.Checked {
				t.Fatalf("target section did not reveal the selected identity: %+v", row)
			}
		})
	}
}

type longSessionDirectory struct{ sidebarFixtureClient }

func (*longSessionDirectory) ListSessions(context.Context, protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	var result protocol.ListSessionsResponse
	for i := range 60 {
		id := fmt.Sprintf("session-%02d", i)
		result.Sessions = append(result.Sessions, protocol.SessionInfo{ID: id, Name: id})
	}
	return result, nil
}

func TestSearchScrollsToDistantSession(t *testing.T) {
	a := newDialogTestApp()
	a.chat.AttachClient(nil, t.TempDir(), &longSessionDirectory{})
	tt := ui.NewTester(a.view, theme.WindowMinWidth, theme.WindowMinHigh)
	scheduleClick(t, tt, "分区 最近对话")
	scheduleClick(t, tt, "搜索会话")
	tt.Type("session-59")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	r := foundationRect(t, tt, "会话 session-59")
	if r.H <= 0 || r.Y < foundationRect(t, tt, "搜索会话").Y || r.Y+r.H > foundationRect(t, tt, "Agent 状态").Y || a.chat.SessionID() != "session-59" {
		t.Fatalf("session outside navigation viewport after search: row=%+v active=%s", r, a.chat.SessionID())
	}
}

type sidebarFixtureClient struct{ chat.Client }

func (*sidebarFixtureClient) Events() <-chan protocol.Event { return nil }
func (*sidebarFixtureClient) CreateSession(_ context.Context, r protocol.SessionRequest) (protocol.SessionResponse, error) {
	id := r.SessionID
	if id == "" {
		id = "design"
	}
	return protocol.SessionResponse{SessionID: id}, nil
}
func (*sidebarFixtureClient) ListSessions(context.Context, protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	return protocol.ListSessionsResponse{Sessions: []protocol.SessionInfo{
		{ID: "design", Name: "界面设计", FirstMessage: "对齐左侧边栏的布局与交互"},
		{ID: "code", Name: "代码审查", FirstMessage: "检查窗口尺寸和键盘可访问性"},
		{ID: "docs", Name: "项目文档", FirstMessage: "整理设计规范与实现记录"},
		{ID: "archived", Name: "已完成的讨论", Archived: true},
	}}, nil
}

func TestSidebarArchiveAndStatusInBothLayouts(t *testing.T) {
	for _, rail := range []bool{false, true} {
		t.Run(fmt.Sprint("rail=", rail), func(t *testing.T) {
			a := newDialogTestApp()
			a.chat.AttachClient(nil, t.TempDir(), &sidebarFixtureClient{})
			a.frame.rail, a.sidecarState = rail, statusOnline
			tt := ui.NewTester(a.view, 880, 580)
			tt.Frame()
			side := foundationRect(t, tt, "workspace-sidebar")
			agent := foundationRect(t, tt, "Agent 状态")
			settings := foundationRect(t, tt, "打开设置")
			foundationInside(t, agent, side.W, side.H)
			foundationInside(t, settings, side.W, side.H)
			if _, ok := tt.Find("会话 已完成的讨论"); ok {
				t.Fatal("archived discussion leaked into the main sidebar")
			}
			if rail {
				task := foundationRect(t, tt, "查看后台任务")
				archive := foundationRect(t, tt, "已归档")
				foundationInside(t, task, side.W, side.H)
				foundationInside(t, archive, side.W, side.H)
			} else {
				// In full mygo-music layout, clicking accountRow opens the upward AppKit menu.
				if err := tt.Click("Agent 状态"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if _, ok := tt.Find("查看后台任务"); !ok {
					t.Fatal("accountMenu missing background tasks item")
				}
				if _, ok := tt.Find("已归档"); !ok {
					t.Fatal("accountMenu missing archived sessions item")
				}
				if err := tt.Click("已归档"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !tt.HasText("已归档的对话") {
					t.Fatal("archived sessions dialog did not open from accountMenu")
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
			}
			if dir := os.Getenv("SIDEBAR_SNAPSHOT_DIR"); dir != "" {
				for _, dark := range []bool{false, true} {
					tt.SetDark(dark)
					tt.Frame()
					writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("footer-rail-%v-dark-%v.png", rail, dark)), tt.Image())
				}
			}
		})
	}
}
