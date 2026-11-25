package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

func TestUsagePanelShowsOwningBotActivity(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		ch := New("")
		binding := team.Context{Team: "team", ID: "context", Bot: "bot", Name: "Old name"}
		ch.team = &teamConversation{binding: binding, run: team.Run{ID: "run", State: "running"}}
		p := &UsagePanel{ch: ch, binding: binding, loading: true}
		ch.team.binding.Name = "Current name"
		tt := ui.NewTester(p.View, 320, 580)
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Move(310, 570)
		tt.Frame()
		if _, ok := tt.Find("用量所属 Bot 形象"); !ok || !tt.HasText("Current name · 用量与能力") {
			t.Fatal("usage panel did not show the current owning Bot")
		}
		before := append([]byte(nil), tt.Image().Pix...)
		tt.Advance(theme.WhaleBob.Duration / 3)
		tt.Frame()
		if changed := !bytes.Equal(before, tt.Image().Pix); changed == reduced {
			t.Fatalf("usage Bot changed=%v, reduced=%v", changed, reduced)
		}
		for _, label := range []string{"查看主任务用量", "查看侧边问答用量", "刷新用量记录"} {
			auditInside(t, tt, label, 320, 580)
		}
		ch.team.binding.ID = "different-context"
		tt.Frame()
		if _, ok := tt.Find("用量所属 Bot 形象"); ok || !tt.HasText("Old name · 用量与能力") {
			t.Fatal("usage panel borrowed another context's identity")
		}
	}
}

func TestUsagePanelPagingSourcesAndBusyRead(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			h, service, s, client, binding, _ := teamManagerFixture(t)
			ctx := context.Background()
			for i := 0; i < 51; i++ {
				id := fmt.Sprintf("usage-%d", i)
				r, _, err := s.AcceptRun(ctx, team.RunRequest{Team: binding.Team, Actor: binding.Bot, Context: binding.ID, ID: id, Request: id, Payload: []byte(`{"text":"fixture"}`)})
				if err != nil {
					t.Fatal(err)
				}
				e := team.RunEvent{Team: binding.Team, Run: r.ID, Generation: r.Generation, Sequence: 1, State: "failed"}
				if i == 50 {
					e.Messages = []team.MessageRef{{ID: "usage-entry", Role: "assistant", SDKEntry: "usage-entry"}}
					e.Execution = &team.RunExecution{Capabilities: &protocol.ExecutionCapabilities{ReadOnly: true, AdvertisedTools: []string{"read"}}, Messages: []protocol.RunMessageRef{{EntryID: "usage-entry", Role: "assistant", Usage: &protocol.UsageEvidence{Model: "test/model", Status: "sdk", Input: 12, Output: 3, TotalTokens: 15}}}}
				}
				if err := s.RecordEvent(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
			ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
			if err != nil {
				t.Fatal(err)
			}
			h.ready(t, ch)
			ch.input = "keep main draft"
			side, err := s.CreateSideChat(ctx, binding.Team, "main", binding.ID, "usage-side")
			if err != nil {
				t.Fatal(err)
			}
			_, host, err := service.ForRuntime(client)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := host.SendSideQuestion(ctx, binding.Team, "main", binding.ID, side.ID, "side-usage-request", "question"); err != nil {
				t.Fatal(err)
			}
			p := ch.NewUsagePanel()
			h.until(t, func() bool { return !p.loading })
			p.launch = func(work func() func()) { work()() }
			tt := ui.NewTester(p.View, 420, 580)
			tt.SetDark(dark)
			if len(p.runs) != 50 || p.runs[0].Run != "usage-50" {
				t.Fatal("wrong initial page", p.runs, p.err)
			}
			oldConnection := h.manager.TeamConnection
			h.manager.TeamConnection = func(Client) (*team.Store, *team.Host, error) { return nil, nil, errors.New("offline fixture") }
			clickModel(t, tt, "较早用量记录")
			if p.err == "" || len(p.runs) != 50 || p.before != 0 || len(p.previous) != 0 {
				t.Fatal("failed page lost committed results or moved its cursor")
			}
			h.manager.TeamConnection = oldConnection
			clickModel(t, tt, "较早用量记录")
			if len(p.runs) != 1 || p.runs[0].Run != "usage-0" {
				t.Fatal("paging lost boundary", p.runs, p.err)
			}
			clickModel(t, tt, "较新用量记录")
			if len(p.runs) != 50 || p.runs[0].Run != "usage-50" {
				t.Fatal("back cursor changed")
			}
			clickModel(t, tt, "查看侧边问答用量")
			if len(p.questions) != 1 || p.questions[0].ID != "side-usage-request" || len(p.runs) != 0 || p.before != 0 {
				t.Fatal("source switch leaked prior page", p.err)
			}
			var jobs []func() func()
			p.launch = func(work func() func()) { jobs = append(jobs, work) }
			clickModel(t, tt, "刷新用量记录")
			clickModel(t, tt, "刷新用量记录")
			clickModel(t, tt, "查看主任务用量")
			if len(jobs) != 1 || !p.side {
				t.Fatal("busy source/read changed")
			}
			jobs[0]()()
			tt.Frame()
			if ch.input != "keep main draft" || len(client.prompts) != 0 || len(client.aborts) != 0 {
				t.Fatal("reading usage touched primary session")
			}
			oldConnection = h.manager.TeamConnection
			h.manager.TeamConnection = func(Client) (*team.Store, *team.Host, error) { return nil, nil, errors.New("offline fixture") }
			p.launch = func(work func() func()) { work()() }
			clickModel(t, tt, "刷新用量记录")
			if p.err == "" || len(p.questions) != 1 {
				t.Fatal("failed refresh lost the last successful results")
			}
			clickModel(t, tt, "查看主任务用量")
			if p.err == "" || !p.side || len(p.questions) != 1 || len(p.runs) != 0 {
				t.Fatal("failed source change relabeled another source's records")
			}
			h.manager.TeamConnection = oldConnection
			clickModel(t, tt, "刷新用量记录")
			if p.err != "" || len(p.questions) != 1 {
				t.Fatal("read retry failed", p.err)
			}
			p.Close()
		})
	}
}
func TestUsageUnknownIsNotZeroCost(t *testing.T) {
	for _, u := range []protocol.UsageEvidence{{}, {Status: "unknown"}, {Status: "", TotalTokens: 15}} {
		if text := usageText(u); !strings.Contains(text, "未知") {
			t.Fatal("legacy/unreported usage treated as known", text)
		}
	}
	if text := usageText(protocol.UsageEvidence{Status: "sdk", Input: 2, Output: 3, CacheRead: 4, TotalTokens: 9}); !strings.Contains(text, "总计 9") || !strings.Contains(text, "缓存读取 4") {
		t.Fatal(text)
	}
}
