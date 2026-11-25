package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

func TestSidePanelShowsOwningBotActivity(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		ch := New("")
		binding := team.Context{Team: "team", ID: "context", Bot: "bot", Name: "Old name"}
		ch.team = &teamConversation{binding: binding}
		p := &SidePanel{ch: ch, binding: binding, answering: true, requestID: "request"}
		ch.team.binding.Name = "Current name"
		tt := ui.NewTester(p.View, 320, 580)
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Move(310, 570)
		tt.Frame()
		if _, ok := tt.Find("侧边问答所属 Bot 形象"); !ok || !tt.HasText("Current name · 侧边问答") {
			t.Fatal("side panel did not show the current owning Bot")
		}
		before := append([]byte(nil), tt.Image().Pix...)
		tt.Advance(theme.WhalePonder.Duration / 3)
		tt.Frame()
		if changed := !bytes.Equal(before, tt.Image().Pix); changed == reduced {
			t.Fatalf("side Bot changed=%v, reduced=%v", changed, reduced)
		}
		for _, label := range []string{"侧边问答历史", "新建侧边问答", "刷新侧边问答"} {
			auditInside(t, tt, label, 320, 580)
		}
		ch.team.binding.ID = "other-context"
		tt.Frame()
		if _, ok := tt.Find("侧边问答所属 Bot 形象"); ok || !tt.HasText("Old name · 侧边问答") {
			t.Fatal("side panel borrowed another context's identity")
		}
	}
}

func TestSidePanelCompletedAnswerUsesCurrentTheme(t *testing.T) {
	ch := New("")
	binding := team.Context{Team: "team", ID: "context", Bot: "bot", Name: "Bot"}
	ch.team = &teamConversation{binding: binding}
	p := &SidePanel{ch: ch, binding: binding, selected: team.SideChat{ID: "chat", Title: "Question"}, md: map[string]*markdown.Options{},
		entries: []team.SideQuestion{{ID: "answer", Question: "Progress?", State: "done", Result: &protocol.SideQuestionResponse{Answer: "完整的回答内容"}}}}
	tt := ui.NewTester(p.View, 320, 580)
	for _, dark := range []bool{true, false} {
		tt.SetDark(dark)
		tt.Frame()
		if !tt.HasText("完整的回答内容") {
			t.Fatal("completed answer was not visible on the first frame")
		}
		palette := theme.PaletteFor(&ui.Theme{Dark: dark})
		if p.md["answer"].Theme == nil || p.md["answer"].Theme.Text != palette.Text {
			t.Fatalf("answer did not update with dark=%v", dark)
		}
	}
}

func sidePanelFixture(t *testing.T) (*managerHarness, *SidePanel, *scopedManagerClient, *team.Store) {
	t.Helper()
	h, _, s, client, binding, _ := teamManagerFixture(t)
	ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	p := ch.NewSidePanel()
	h.until(t, func() bool { return !p.loading })
	p.launch = func(work func() func()) { work()() }
	return h, p, client, s
}

func TestSidePanelDoesNotShowEmptyOnReadFailure(t *testing.T) {
	h, p, _, _ := sidePanelFixture(t)
	tt := ui.NewTester(p.View, 420, 580)
	var jobs []func() func()
	p.launch = func(work func() func()) { jobs = append(jobs, work) }
	original := h.manager.TeamConnection
	h.manager.TeamConnection = func(Client) (*team.Store, *team.Host, error) { return nil, nil, errors.New("offline fixture") }
	p.refresh()
	tt.Frame()
	if !tt.HasText("正在读取…") || tt.HasText("暂无问答，点击新建开始。") {
		t.Fatal("pending history read appeared empty")
	}
	jobs[0]()()
	tt.Frame()
	if p.err == "" || tt.HasText("暂无问答，点击新建开始。") {
		t.Fatal("failed history read appeared empty")
	}
	h.manager.TeamConnection = original
	p.launch = func(work func() func()) { work()() }
	p.refresh()
	tt.Frame()
	if p.err != "" || !tt.HasText("暂无问答，点击新建开始。") {
		t.Fatal("successful empty history was not shown")
	}
	p.create()
	selected := p.selected
	h.manager.TeamConnection = func(Client) (*team.Store, *team.Host, error) { return nil, nil, errors.New("offline fixture") }
	p.selectChat(selected)
	tt.Frame()
	if p.err == "" || tt.HasText("可以询问已完成的工作、当前进度或已有结论。") {
		t.Fatal("failed question read appeared as an empty conversation")
	}
	h.manager.TeamConnection = original
}

func TestSidePanelSendHistoryDraftArchiveAndReopen(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			h, p, client, _ := sidePanelFixture(t)
			p.ch.input = "主聊天未发送草稿"
			var calls int
			client.sideHook = func(_ context.Context, r protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
				calls++
				if r.Scope == nil || r.Scope.ContextID != p.binding.ID {
					t.Fatal("lost source")
				}
				return protocol.SideQuestionResponse{SessionID: r.SessionID, QuestionID: r.QuestionID, State: "done", Answer: "已经完成"}, nil
			}
			tt := ui.NewTester(p.View, 420, 580)
			tt.SetDark(dark)
			clickModel(t, tt, "新建侧边问答")
			first := p.selected.ID
			clickModel(t, tt, "侧边问答输入")
			tt.Type("当前进度")
			tt.Key(ui.Cmd, ui.KeyEnter)
			if calls != 1 || p.draft != "" || len(p.entries) != 1 || p.entries[0].State != "done" {
				t.Fatalf("send did not settle: calls=%d entries=%+v err=%s", calls, p.entries, p.err)
			}
			clickModel(t, tt, "侧边问答输入")
			tt.Type("第一份草稿")
			clickModel(t, tt, "新建侧边问答")
			second := p.selected.ID
			clickModel(t, tt, "侧边问答输入")
			tt.Type("第二份草稿")
			clickModel(t, tt, "侧边问答历史")
			clickModel(t, tt, "打开侧边问答 "+first)
			if p.draft != "第一份草稿" || len(p.entries) != 1 {
				t.Fatal("lost first draft/history", p.draft, p.entries)
			}
			clickModel(t, tt, "归档或打开侧边问答")
			tt.Key(ui.Cmd, ui.KeyEnter)
			if calls != 1 || !p.selected.Closed || p.draft != "第一份草稿" {
				t.Fatal("archive sent or lost draft")
			}
			clickModel(t, tt, "归档或打开侧边问答")
			clickModel(t, tt, "侧边问答历史")
			clickModel(t, tt, "打开侧边问答 "+second)
			if p.draft != "第二份草稿" || p.ch.input != "主聊天未发送草稿" || len(client.prompts) != 0 || len(client.aborts) != 0 {
				t.Fatal("source or draft isolation failed")
			}
			p.Close()
			restored := p.ch.NewSidePanel()
			h.until(t, func() bool { return !restored.loading })
			// Read through the same durable repository with a new pane, not old UI state.
			restored.Close()
		})
	}
}

func TestSidePanelBusyStopAndFailurePreserveDraft(t *testing.T) {
	h, p, client, s := sidePanelFixture(t)
	tt := ui.NewTester(p.View, 420, 580)
	clickModel(t, tt, "新建侧边问答")
	entered := make(chan struct{})
	client.sideHook = func(ctx context.Context, r protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		close(entered)
		<-ctx.Done()
		return protocol.SideQuestionResponse{}, ctx.Err()
	}
	p.launch = nil
	clickModel(t, tt, "侧边问答输入")
	tt.Type("请继续说明")
	clickModel(t, tt, "发送侧边问答")
	<-entered
	original := p.selected.ID
	clickModel(t, tt, "新建侧边问答")
	clickModel(t, tt, "刷新侧边问答")
	tt.Key(ui.Cmd, ui.KeyEnter)
	if p.selected.ID != original || p.loading {
		t.Fatal("busy controls changed source or scheduled stale read")
	}
	var stopJobs []func() func()
	p.launch = func(work func() func()) { stopJobs = append(stopJobs, work) }
	clickModel(t, tt, "停止侧边问答")
	if len(stopJobs) != 1 {
		t.Fatal("stop was not scheduled")
	}
	applyStop := stopJobs[0]()
	h.until(t, func() bool { return !p.answering })
	tt.Frame()
	clickModel(t, tt, "新建侧边问答")
	clickModel(t, tt, "刷新侧边问答")
	tt.Key(ui.Cmd, ui.KeyEnter)
	if len(stopJobs) != 1 || p.selected.ID != original || !p.stopping {
		t.Fatal("new operation overtook pending stop settlement")
	}
	applyStop()
	entries, err := s.SideQuestions(context.Background(), p.binding.Team, p.actor, p.binding.ID, original)
	if err != nil || len(entries) != 1 || entries[0].State != "cancelled" || p.draft != "请继续说明" || len(client.aborts) != 0 {
		t.Fatal("stop failed", entries, err, p.draft)
	}
	client.sideHook = func(_ context.Context, r protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		return protocol.SideQuestionResponse{SessionID: r.SessionID, QuestionID: r.QuestionID, State: "failed", Error: "fixture failed"}, nil
	}
	p.launch = func(work func() func()) { work()() }
	tt.Frame()
	clickModel(t, tt, "发送侧边问答")
	if p.draft != "请继续说明" || len(p.entries) != 2 || p.entries[1].State != "failed" {
		t.Fatal("failure lost draft", p.entries, p.err)
	}
	p.Close()
	restored := p.ch.NewSidePanel()
	h.until(t, func() bool { return !restored.loading })
	restored.launch = func(work func() func()) { work()() }
	rt := ui.NewTester(restored.View, 420, 580)
	clickModel(t, rt, "打开侧边问答 "+original)
	if len(restored.entries) != 2 || restored.entries[0].State != "cancelled" || restored.entries[1].State != "failed" {
		t.Fatal("durable history not restored", restored.entries)
	}
	restored.Close()
}

func TestSidePanelCloseBeforeQueuedSendNeverStartsModel(t *testing.T) {
	_, p, client, s := sidePanelFixture(t)
	tt := ui.NewTester(p.View, 420, 580)
	clickModel(t, tt, "新建侧边问答")
	var calls atomic.Int32
	client.sideHook = func(_ context.Context, r protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		calls.Add(1)
		return protocol.SideQuestionResponse{}, nil
	}
	var jobs []func() func()
	p.launch = func(work func() func()) { jobs = append(jobs, work) }
	clickModel(t, tt, "侧边问答输入")
	tt.Type("关闭前未开始")
	clickModel(t, tt, "发送侧边问答")
	p.Close()
	if len(jobs) != 2 {
		t.Fatal("close did not schedule stop", len(jobs))
	}
	jobs[1]()()
	jobs[0]()()
	entries, err := s.SideQuestions(context.Background(), p.binding.Team, p.actor, p.binding.ID, p.selected.ID)
	if err != nil || calls.Load() != 0 || len(entries) != 0 {
		t.Fatal("late send ran after close", calls.Load(), entries, err)
	}
}

func TestNewSidePanelCreatesConversationForDetails(t *testing.T) {
	h, original, _, _ := sidePanelFixture(t)
	panel := original.ch.NewSidePanelForNewChat()
	if panel == nil {
		t.Fatal("details did not create a panel")
	}
	h.until(t, func() bool { return !panel.loading })
	if panel.err != "" || panel.selected.ID == "" || panel.listing {
		t.Fatalf("new side conversation was not opened: id=%q listing=%v error=%q", panel.selected.ID, panel.listing, panel.err)
	}
}
