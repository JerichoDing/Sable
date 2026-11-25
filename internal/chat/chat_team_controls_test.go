package chat

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

func TestTeamControlsWrapAndKeepTheirActions(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{260, 360} {
			ch := New("")
			binding := team.Context{Team: "team-a", Bot: "bot-a", Kind: "group", GroupName: "Group", Name: "Bot"}
			ch.team = &teamConversation{binding: binding, run: team.Run{State: "needs_attention"}, mainActor: "main"}
			var returned team.Context
			ch.manager = &Manager{OnGroupSelect: func(b team.Context) { returned = b }}
			opened := false
			ch.OnBotDetails = func() { opened = true }
			tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.teamControls(c) }, width, 400)
			tt.SetDark(dark)
			tt.Frame()
			for _, label := range []string{"返回所属群聊", "打开 Bot 记忆", "打开 Bot 配置", "刷新 Bot 历史", "核对 Bot 运行结果", "处理 Bot 未知运行"} {
				auditInside(t, tt, label, float32(width), 400)
			}
			if err := tt.Click("打开 Bot 配置"); err != nil {
				t.Fatal(err)
			}
			if !opened {
				t.Fatal("wrapped settings action did not fire")
			}
			if err := tt.Click("返回所属群聊"); err != nil {
				t.Fatal(err)
			}
			if returned.Team != binding.Team || returned.Bot != binding.Bot || returned.Kind != "group" {
				t.Fatal("wrapped action routed to a different conversation")
			}
			if err := tt.Click("刷新 Bot 历史"); err != nil {
				t.Fatal(err)
			}
			if ch.history.resuming {
				t.Fatal("disabled refresh fired while the run needed attention")
			}
		}
	}
}

func TestTeamControlPointerFeedback(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		ch := New("")
		ch.team = &teamConversation{binding: team.Context{Name: "Bot"}}
		opened := false
		ch.OnBotDetails = func() { opened = true }
		tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.teamControls(c) }, 360, 250)
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Frame()
		r, ok := tt.Find("打开 Bot 配置")
		if !ok {
			t.Fatal("missing settings action")
		}
		x, y := int(r.X+theme.Space1), int(r.Y+r.H/2)
		before := tt.Image().RGBAAt(x, y)
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(theme.ColorFade * 2)
		tt.Frame()
		hover := tt.Image().RGBAAt(x, y)
		if hover == before {
			t.Fatalf("hover had no feedback (reduced motion %v)", reduced)
		}
		tt.Press(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(theme.MotionBase)
		tt.Frame()
		if press := tt.Image().RGBAAt(x, y); press == hover {
			t.Fatalf("press had no feedback (reduced motion %v)", reduced)
		}
		tt.Release(r.X+r.W/2, r.Y+r.H/2)
		if !opened {
			t.Fatal("press feedback prevented the action")
		}
	}
}

func TestTeamControlsResumeNoticeFitsAndCanCancel(t *testing.T) {
	ch := New("")
	ch.team = &teamConversation{binding: team.Context{Name: "Bot"}, run: team.Run{State: "failed"}, resumeOf: "earlier"}
	ch.input = "保留草稿"
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.teamControls(c) }, 260, 400)
	tt.Frame()
	auditInside(t, tt, "取消 Bot 恢复", 260, 400)
	if err := tt.Click("取消 Bot 恢复"); err != nil {
		t.Fatal(err)
	}
	if ch.team.resumeOf != "" || ch.input != "保留草稿" {
		t.Fatal("cancel did not preserve the chat draft")
	}
}
