package chat

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/team"
)

func TestTeamUIUnknownResolutionRequiresReasonAndKeepsFailedDraft(t *testing.T) {
	h, _, s, c, one, _ := teamManagerFixture(t)
	ctx := context.Background()
	if _, _, err := s.AcceptRun(ctx, team.RunRequest{Team: one.Team, Actor: one.Bot, Context: one.ID, ID: "unknown", Request: "unknown-request", Payload: []byte(`{"text":"old task"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecoverInterrupted(ctx, one.Team); err != nil {
		t.Fatal(err)
	}
	run, err := s.Run(ctx, one.Team, "unknown")
	if err != nil {
		t.Fatal(err)
	}
	a, err := h.manager.OpenTeam(one, one.Bot, run)
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, a)
	a.SetTeamMainActor(one.Team, "main")
	tt := ui.NewTester(a.ViewCompact, 880, 580)
	click := func(label string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("处理 Bot 未知运行")
	click("确认 Bot 人工处置")
	select {
	case <-c.quiescence:
		t.Fatal("empty reason closed session")
	default:
	}
	click("Bot 人工处置理由")
	tt.Type("已检查文件，保留未知结果并结束旧任务")
	reason := a.team.reason
	click("取消 Bot 人工处置")
	click("处理 Bot 未知运行")
	if a.team.reason != reason {
		t.Fatal("reason lost on cancel")
	}
	c.failQuiescence.Store(true)
	click("确认 Bot 人工处置")
	h.until(t, func() bool { return !a.team.busy })
	if a.team.run.State != "interrupted" || a.team.reason != reason || !a.team.resolutionOpen || a.team.err == "" {
		t.Fatal("failed close released Run or lost reason")
	}
	c.failQuiescence.Store(false)
	click("确认 Bot 人工处置")
	h.until(t, func() bool { return !a.team.busy })
	if a.team.run.State != "abandoned" || a.team.resolutionOpen {
		t.Fatal("manual resolution not applied")
	}
	select {
	case <-c.prompts:
		t.Fatal("resolution sent a new prompt")
	default:
	}
	click("恢复 Bot 任务")
	if a.team.resumeOf != "unknown" || a.input != "" {
		t.Fatal("recovery reused old text")
	}
	click("消息输入")
	tt.Type("只处理新确认的部分")
	click("发送")
	prompt := h.prompt(t)
	next, err := s.Run(ctx, one.Team, prompt.RunID)
	if err != nil || next.ResumeOf != "unknown" || prompt.Text != "只处理新确认的部分" {
		t.Fatal(next, prompt, err)
	}
}
