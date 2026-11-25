package app

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/services/automation"
	"mygo-pilot/internal/team"
)

// Persist real delivery/run relationships without a sidecar or model request.
type recordNavigationRuntime struct{}

func (recordNavigationRuntime) CreateSession(_ context.Context, r protocol.SessionRequest) (protocol.SessionResponse, error) {
	return protocol.SessionResponse{SessionID: r.SessionID}, nil
}
func (recordNavigationRuntime) Prompt(context.Context, protocol.PromptRequest) error { return nil }
func (recordNavigationRuntime) Abort(context.Context, protocol.AbortRequest) error   { return nil }

func TestTeamRecordRoundTripRestoresScrollFocusAndParent(t *testing.T) {
	for _, page := range []string{"messages", "goal", "handoff", "automation"} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dark=%v", page, dark), func(t *testing.T) {
				a := groupConversationTestApp(t)
				a.sessionManager = chat.NewManager(nil, a.newChat, nil)
				a.chat = a.sessionManager.Open(a.projectRoot, "origin", nil)
				a.chats[0] = a.chat
				a.sessionManager.TeamRecordReturn = a.teamRecordReturnAction
				t.Cleanup(a.sessionManager.Close)
				ctx := context.Background()
				s, err := a.teamRuntime.Repository(ctx)
				if err != nil {
					t.Fatal(err)
				}
				u := &a.teamUI
				long := strings.Repeat("检查这一项的完整证据。\n", 32)
				var historyID string
				switch page {
				case "messages":
					_, err = s.PostGroup(ctx, u.teamID, u.actor, "messages", "record-post", long)
				case "goal":
					var g team.Goal
					g, err = s.ApplyGoal(ctx, u.teamID, u.actor, "messages", protocol.GroupGoalCommand{Action: "draft", RequestID: "draft", GoalID: "record-goal", Title: "检查目标", Objective: long}, "", true)
					if err == nil {
						_, err = s.ApplyGoal(ctx, u.teamID, u.actor, "messages", protocol.GroupGoalCommand{Action: "start", RequestID: "start", GoalID: g.ID, Revision: g.Revision, Title: "检查目标", Objective: long, Acceptance: "完成检查", Stages: []protocol.GroupGoalStageSpec{{Title: "第一阶段", Acceptance: "保留证据", Tasks: []protocol.GroupGoalTaskSpec{{Bot: u.actor, Task: "检查"}}}}}, "", false)
					}
				case "handoff":
					var b team.Context
					b, err = s.GroupContext(ctx, u.teamID, u.actor, "messages", u.actor)
					if err != nil {
						t.Fatal(err)
					}
					var run team.Run
					run, _, err = s.AcceptRun(ctx, team.RunRequest{Team: u.teamID, Actor: u.actor, Context: b.ID, ID: "parent-run", Request: "parent-request", Payload: []byte(`{"text":"delegate"}`)})
					if err != nil {
						t.Fatal(err)
					}
					err = s.RecordEvent(ctx, team.RunEvent{Team: u.teamID, Run: run.ID, Generation: run.Generation, Sequence: 1, State: "running"})
					if err != nil {
						t.Fatal(err)
					}
					_, err = s.SendHandoff(ctx, u.teamID, u.actor, run.ID, protocol.GroupHandoffCommand{RequestID: "handoff", Target: "Research", Message: long})
				case "automation":
					var task team.BotAutomation
					now := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)
					task, err = s.SaveBotAutomation(ctx, u.actor, team.BotAutomation{Team: u.teamID, ID: "record-task", Bot: u.actor, Enabled: true, Spec: automation.Task{Name: "检查任务", Prompt: long, Sched: automation.Interval, Minutes: 60}}, now)
					if err == nil {
						_, err = s.QueueBotAutomation(ctx, u.teamID, u.actor, task.ID, "manual", now)
					}
					historyID = task.ID
				}
				if err != nil {
					t.Fatal(err)
				}
				host := team.NewHost(s, recordNavigationRuntime{})
				t.Cleanup(func() { _ = host.Disconnect() })
				if _, err = host.DrainDeliveries(ctx); err != nil {
					t.Fatal(err)
				}
				a.nav = "team"
				a.refreshTeam()
				if page == "automation" {
					for _, b := range u.bots {
						if b.ID == u.actor {
							a.openBotAutomations(b)
							break
						}
					}
				} else {
					a.openTeamGroup(u.groups[0])
				}
				tt := foundationTester(a, 360, 640, func(c *ui.Context) {
					if a.nav == "chat" {
						a.chat.ViewCompact(c)
					} else {
						a.teamView(c)
					}
				})
				tt.SetDark(dark)
				var key, label, scrollPage string
				switch page {
				case "messages":
					key, label, scrollPage = "group-result-"+u.groupPosts[0].Deliveries[0].ID, "返回群消息", "messages"
				case "goal":
					scheduleClick(t, tt, "group-goal")
					key, label, scrollPage = "goal-result-"+u.goal.Plan.Stages[0].Tasks[0].Delivery, "返回群目标", "goal"
				case "handoff":
					scheduleClick(t, tt, "group-handoffs")
					key, label, scrollPage = "handoff-result-"+u.handoffs[0].ID, "返回协作交接", "handoff"
				case "automation":
					tt.Scroll(300, 480, 0, 5000)
					tt.Frame()
					scheduleClick(t, tt, "查看定时任务运行记录 检查任务")
					key, label, scrollPage = "查看"+u.automationPages[u.teamID+"/"+u.actor].history[0].CreatedAt.In(time.Local).Format("01-02 15:04")+" 手动运行的会话", "返回任务记录", "bot-automation-page"
					a.botAutomationPage().draft.name = "未提交的任务草稿"
				}
				a.groupComposer().text = "未发送的群草稿"
				tt.Scroll(300, 400, 0, 5000)
				tt.Frame()
				scroll := a.teamPageScroll(scrollPage)
				y, depth := scroll.Y, u.routes.Len()
				maxBefore := scroll.MaxY
				if y <= 0 {
					t.Fatal("fixture did not scroll")
				}
				scheduleClick(t, tt, key)
				if a.nav != "chat" || u.recordReturn == nil {
					t.Fatalf("record did not open: %s", u.err)
				}
				foundationInside(t, foundationRect(t, tt, label), 360, 640)
				deepNavigationPreview(t, tt, fmt.Sprintf("record-%s-%v.png", page, dark))
				if page == "goal" {
					// Inspecting a further Bot page must not consume the record parent.
					_, botID := a.chat.TeamIdentity()
					for _, b := range u.bots {
						if b.ID == botID {
							a.openBotCapabilitiesFromChat(a.chat, b, nil)
							break
						}
					}
					tt.Frame()
					scheduleClick(t, tt, "返回会话")
					if a.nav != "chat" {
						t.Fatal("nested capability return lost inspected conversation")
					}
				}
				scheduleClick(t, tt, label)
				tt.Frame()
				// Opening the first member model can reveal the activity dock.
				// Allow only the viewport change needed to reveal the record.
				if a.nav != "team" || u.routes.Len() != depth || !tt.Focused(key) || math.Abs(float64(scroll.Y-y)) > math.Abs(float64(scroll.MaxY-maxBefore))+1 {
					t.Fatalf("lost record route/focus/offset: nav=%s depth=%d/%d focus=%v y=%v/%v", a.nav, u.routes.Len(), depth, tt.Focused(key), scroll.Y, y)
				}
				foundationInside(t, foundationRect(t, tt, key), 360, 640)
				if a.groupComposer().text != "未发送的群草稿" {
					t.Fatal("lost group draft")
				}
				if page == "automation" {
					if a.botAutomationPage().historyID != historyID || a.botAutomationPage().draft.name != "未提交的任务草稿" {
						t.Fatal("lost expanded history or task draft")
					}
					scheduleClick(t, tt, "返回团队")
					if u.automationBot != "" {
						t.Fatal("second back did not reach team")
					}
				} else {
					if page != "messages" {
						scheduleClick(t, tt, "group-back")
						if u.goalOpen || u.handoffOpen || u.groupOpen != "messages" {
							t.Fatal("second back skipped group messages")
						}
					}
					scheduleClick(t, tt, "group-back")
					if u.groupOpen != "" {
						t.Fatal("back did not reach group list")
					}
				}
			})
		}
	}
}

func TestTeamRecordReturnRestoresSplitAcrossProjects(t *testing.T) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	t.Cleanup(func() {
		if a.term != nil {
			a.term.Close()
		}
	})
	root := a.projectRoot
	primary, secondary := a.sessionManager.Open(root, "primary", nil), a.sessionManager.Open(root, "secondary", nil)
	a.chat, a.chats[0], a.chats[1], a.split, a.nav = primary, primary, secondary, true, "team"
	a.openTeamGroup(a.teamUI.groups[0])
	a.selectGroupPage("goal")
	binding := team.Context{Team: a.teamUI.teamID, Bot: a.teamUI.actor, ID: "cross-project", SessionID: "cross-project-session", Kind: "group", Conversation: "messages", ProjectRoot: t.TempDir()}
	view, err := a.sessionManager.OpenTeam(binding, a.teamUI.actor, team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	a.showTeamRecordSession(view, "record")
	if a.projectRoot == root || a.split {
		t.Fatal("fixture did not switch presentation project")
	}
	if _, action := a.teamRecordReturnAction(primary); action != nil {
		t.Fatal("return action leaked to another pane")
	}
	_, action := a.teamRecordReturnAction(view)
	if action == nil {
		t.Fatal("missing source action")
	}
	action()
	if a.nav != "team" || a.projectRoot != root || !a.split || a.chat != primary || a.chats[1] != secondary || !a.teamUI.goalOpen || a.teamUI.routes.Len() != 2 {
		t.Fatalf("record return lost source: nav=%s root=%q want=%q split=%v primary=%v secondary=%v goal=%v depth=%d", a.nav, a.projectRoot, root, a.split, a.chat == primary, a.chats[1] == secondary, a.teamUI.goalOpen, a.teamUI.routes.Len())
	}
}

func TestTeamRecordReturnDoesNotOverrideExplicitNavigation(t *testing.T) {
	for _, destination := range []string{"team", "session"} {
		t.Run(destination, func(t *testing.T) {
			a := groupConversationTestApp(t)
			a.sessionManager = chat.NewManager(nil, a.newChat, nil)
			t.Cleanup(a.sessionManager.Close)
			a.chat = a.sessionManager.Open(a.projectRoot, "origin", nil)
			a.nav = "team"
			a.openTeamGroup(a.teamUI.groups[0])
			view := a.sessionManager.Open(a.projectRoot, "inspected", nil)
			a.showTeamRecordSession(view, "record")
			_, stale := a.teamRecordReturnAction(view)
			if stale == nil {
				t.Fatal("missing source action")
			}
			other := a.sessionManager.Open(a.projectRoot, "other", nil)
			if destination == "team" {
				a.openTeamHub()
			} else {
				a.showManagedSession(nil, other)
			}
			stale()
			if _, action := a.teamRecordReturnAction(view); action != nil || a.teamUI.recordReturn != nil {
				t.Fatal("stale record source survived explicit navigation")
			}
			if destination == "team" && (a.nav != "team" || a.teamUI.groupOpen != "") {
				t.Fatal("late return reopened group")
			}
			if destination == "session" && (a.nav != "chat" || a.chat != other) {
				t.Fatal("late return replaced selected session")
			}
		})
	}
}
