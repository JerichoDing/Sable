package chat

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/team"
	"sable/internal/theme"
)

func TestBotDetailsRoutesToItsOwnUsageAndAutomation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		ch := selectorFixture()
		ch.team = &teamConversation{binding: team.Context{Team: "team-a", Bot: "bot-a", Kind: "direct"}}
		ch.manager = &Manager{}
		ch.rightPanel = panelDetails
		ch.detailUsage = &UsagePanel{ch: ch, binding: ch.team.binding}
		var automation team.Context
		ch.manager.OnBotAutomationSelect = func(b team.Context) { automation = b }
		tt := ui.NewTester(func(c *ui.Context) {
			ch.pal = theme.PaletteFor(c.Theme())
			ui.Row(c).Fill().Children(func() { ch.rightPanelView(c) })
		}, 360, 800)
		tt.SetDark(dark)
		clickModel(t, tt, "查看 Bot 会话用量")
		if ch.detailContent == nil || ch.detailUsage.binding.Bot != "bot-a" {
			t.Fatal("usage did not stay in its owning details")
		}
		clickModel(t, tt, "返回 Bot 详情")
		clickModel(t, tt, "管理 Bot 定时任务")
		if automation.Team != "team-a" || automation.Bot != "bot-a" {
			t.Fatal("details routed to another context")
		}
	}
}

func TestBotDetailsRunRecordUsesOriginatingContext(t *testing.T) {
	for _, tc := range []struct{ kind, task, group, source string }{
		{"direct", "", "", "Bot 私聊"},
		{"direct", "nightly", "", "定时任务 · nightly"},
		{"group", "", "评审组", "群聊 · 评审组"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			ch := selectorFixture()
			ch.team = &teamConversation{binding: team.Context{Team: "team", ID: "owned", Bot: "bot", Kind: tc.kind, AutomationTask: tc.task, GroupName: tc.group}, actor: "bot", run: team.Run{ID: "previous", State: "interrupted"}}
			pending := make(chan func(), 2)
			ch.manager = NewManager(nil, nil, func(fn func()) { pending <- fn })
			ch.rightPanel = panelDetails
			tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.rightPanelView(c) }, 380, 1100)
			if !tt.HasText(tc.source + " · 结果待确认") {
				t.Fatal("detail lost the source or unresolved outcome")
			}
			ch.runActive, ch.runID = true, "new"
			tt.Frame()
			if !tt.HasText(tc.source + " · 正在提交") {
				t.Fatal("pending submission displayed the previous outcome")
			}
			clickModel(t, tt, "查看 Bot 会话用量")
			first := ch.detailUsage
			if first == nil || first.binding.ID != "owned" || first.actor != "bot" {
				t.Fatal("run record lost its source context or actor")
			}
			clickModel(t, tt, "返回 Bot 详情")
			if !tt.Focused("查看 Bot 会话用量") {
				t.Fatal("return lost keyboard focus")
			}
			clickModel(t, tt, "查看 Bot 会话用量")
			if first != ch.detailUsage {
				t.Fatal("returning to the same context lost its record page")
			}
			if tc.kind == "group" {
				ch.team.actor = "main"
				tt.Frame()
				if !first.closed || ch.detailUsage == first || ch.detailUsage.actor != "main" {
					t.Fatal("group inspection reused another actor's record page")
				}
			}
		})
	}
}

func TestBotDetailsBrowserFitsNarrowPanel(t *testing.T) {
	for _, dark := range []bool{false, true} {
		ch := selectorFixture()
		ch.team = &teamConversation{binding: team.Context{Team: "t", Bot: "b", Kind: "direct", Instructions: "简短说明"}}
		ch.rightPanel = panelDetails
		opened := ""
		ch.OnOpenWorkspacePanel = func(kind string) { opened = kind }
		tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.rightPanelView(c) }, 260, 580)
		tt.SetDark(dark)
		tt.Frame()
		details := auditInside(t, tt, "Bot 详情标签", 260, 580)
		button := auditInside(t, tt, "打开会话浏览器", 260, 580)
		if details.X+details.W > button.X {
			t.Fatal("details and browser tabs overlap")
		}
		clickModel(t, tt, "打开会话浏览器")
		if opened != "detail-browser" {
			t.Fatal("narrow browser entry did not use the details route")
		}
	}
}

func TestBotDetailsCapabilityFitsNarrowPanel(t *testing.T) {
	for _, dark := range []bool{false, true} {
		ch := selectorFixture()
		ch.team = &teamConversation{binding: team.Context{Team: "t", Bot: "b", Kind: "direct"}}
		ch.rightPanel = panelDetails
		opened := false
		ch.OnBotCapabilities = func() { opened = true }
		tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.rightPanelView(c) }, 260, 580)
		tt.SetDark(dark)
		tt.Frame()
		tt.Scroll(130, 350, 0, 200)
		tt.Frame()
		auditInside(t, tt, "管理 Bot 能力", 260, 580)
		clickModel(t, tt, "管理 Bot 能力")
		if !opened {
			t.Fatal("narrow capability entry did not open")
		}
	}
}

func TestBotDetailsInstructionsExpandAndUpdate(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			ch := selectorFixture()
			ch.team = &teamConversation{binding: team.Context{Team: "team-a", Bot: "bot-a", Kind: "direct", Instructions: strings.Repeat("说明内容用于验证换行与完整展示。", 30)}}
			ch.rightPanel = panelDetails
			opened := false
			ch.OnBotDetails = func() { opened = true }
			tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.rightPanelView(c) }, 360, 1000)
			tt.SetDark(dark)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			before, ok := tt.Find("Bot 说明内容")
			if !ok {
				t.Fatal("saved instructions not shown")
			}
			clickModel(t, tt, "展开 Bot 说明")
			tt.Advance(theme.MotionBase / 4)
			tt.Frame()
			mid, _ := tt.Find("Bot 说明内容")
			tt.Advance(theme.MotionSlow * 2)
			tt.Frame()
			after, ok := tt.Find("Bot 说明内容")
			if !ok || after.H <= before.H {
				t.Fatalf("instructions did not expand: before=%+v after=%+v reduced=%v dark=%v", before, after, reduced, dark)
			}
			if !reduced && (mid.H <= before.H || mid.H >= after.H) {
				t.Fatalf("instruction expansion skipped motion: before=%+v mid=%+v after=%+v", before, mid, after)
			}
			if reduced && mid.H != after.H {
				t.Fatalf("instruction expansion moved with reduced motion: mid=%+v after=%+v", mid, after)
			}
			if _, ok := tt.Find("收起 Bot 说明"); !ok {
				t.Fatal("collapse action missing")
			}
			ch.ClosePanel()
			ch.rightPanel = panelDetails
			tt.Frame()
			if _, ok := tt.Find("展开 Bot 说明"); !ok {
				t.Fatal("reopening details retained old expansion")
			}
			ch.UpdateTeamBot(team.Bot{Team: "team-a", ID: "bot-a", Instructions: ""})
			tt.Frame()
			clickModel(t, tt, "添加 Bot 说明")
			if !opened {
				t.Fatal("empty instructions did not open Bot settings")
			}
		}
	}
}

func TestBotDetailsInstructionsCanCollapseAndShortTextIsReadable(t *testing.T) {
	ch := selectorFixture()
	ch.team = &teamConversation{binding: team.Context{Team: "team-a", Bot: "bot-a", Kind: "direct", Instructions: strings.Repeat("短行说明\n", 8)}}
	ch.rightPanel = panelDetails
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.rightPanelView(c) }, 360, 1100)
	tt.Frame()
	before, _ := tt.Find("Bot 说明内容")
	clickModel(t, tt, "展开 Bot 说明")
	tt.Advance(theme.MotionSlow * 2)
	tt.Frame()
	clickModel(t, tt, "收起 Bot 说明")
	tt.Advance(theme.MotionSlow * 2)
	tt.Frame()
	after, _ := tt.Find("Bot 说明内容")
	if after.H != before.H {
		t.Fatalf("collapse did not restore preview: %v -> %v", before.H, after.H)
	}
	short := strings.Repeat("很长的连续中文文本", 12)
	ch.UpdateTeamBot(team.Bot{Team: "team-a", ID: "bot-a", Instructions: short})
	tt.Frame()
	if _, ok := tt.Find("展开 Bot 说明"); ok {
		t.Fatal("short description was unnecessarily truncated")
	}
	if _, ok := tt.Find(short); !ok {
		t.Fatal("description text was not exposed to accessibility")
	}
}

func TestBotDetailTabsKeyboardOpensBrowser(t *testing.T) {
	ch := selectorFixture()
	ch.team = &teamConversation{binding: team.Context{Team: "t", Bot: "b", Kind: "direct"}}
	ch.rightPanel = panelDetails
	opened := ""
	ch.OnOpenWorkspacePanel = func(kind string) { opened = kind }
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.rightPanelView(c) }, 360, 700)
	clickModel(t, tt, "Bot 详情标签")
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("打开会话浏览器") {
		t.Fatal("browser tab was not reachable by keyboard")
	}
	tt.Key(0, ui.KeyEnter)
	if opened != "detail-browser" {
		t.Fatalf("browser tab opened %q", opened)
	}
}
