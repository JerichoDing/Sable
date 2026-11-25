package chat

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/protocol"
)

type questionRecorder struct {
	*fakeClient
	sent chan protocol.ResolveQuestionRequest
}

func (f *questionRecorder) ResolveQuestion(_ context.Context, req protocol.ResolveQuestionRequest) error {
	f.sent <- req
	return nil
}

// TestQuestionBannerUI 验证提问横幅交互（PP-02 Task 4）：选项渲染、
// 单选互斥与提交、多选叠加、未选满时提交无副作用。
func TestQuestionBannerUI(t *testing.T) {
	fake := &questionRecorder{newFakeClient(), make(chan protocol.ResolveQuestionRequest, 1)}
	ch := New("")
	ch.mu.Lock()
	ch.client = fake
	ch.sessionID = "s-ui"
	ch.mu.Unlock()
	ch.onQuestionRequest(protocol.Event{
		Type: protocol.EventQuestionRequest, SessionID: "s-ui", QuestionID: "qu1",
		Questions: []protocol.Question{
			{
				Question: "主题偏好？", Header: "主题",
				Options: []protocol.QuestionOption{
					{Label: "深色", Description: "夜间友好"},
					{Label: "浅色"},
				},
			},
			{
				Question: "启用哪些模块？", MultiSelect: true,
				Options: []protocol.QuestionOption{{Label: "记忆"}, {Label: "规划"}},
			},
		},
	})
	tt := ui.NewTester(ch.View, 900, 640)
	tt.Frame()

	if !tt.HasText("Agent 提问") || !tt.HasText("主题偏好？") || !tt.HasText("夜间友好") {
		t.Fatal("横幅题面/说明缺失")
	}
	if !tt.HasText("可多选") {
		t.Fatal("多选提示缺失")
	}

	// 未选满时点提交：无 RPC。
	if err := tt.Click("question-submit"); err != nil {
		t.Fatalf("提交按钮不可点：%v", err)
	}
	tt.Frame()
	if ch.question == nil {
		t.Fatal("incomplete submission dismissed the pending request")
	}
	select {
	case req := <-fake.sent:
		t.Fatalf("incomplete submission reached RPC: %+v", req)
	default:
	}

	// 单选互斥：点「浅色」再点「深色」→ 只剩深色。
	if err := tt.Click("question-opt-1-浅色"); err != nil {
		t.Fatalf("点击浅色失败：%v", err)
	}
	tt.Frame()
	if err := tt.Click("question-opt-1-深色"); err != nil {
		t.Fatalf("点击深色失败：%v", err)
	}
	tt.Frame()
	if ch.qsel[0]["浅色"] {
		t.Fatal("单选未互斥")
	}
	// 多选两枚。
	if err := tt.Click("question-opt-2-记忆"); err != nil {
		t.Fatalf("点击记忆失败：%v", err)
	}
	tt.Frame()
	if err := tt.Click("question-opt-2-规划"); err != nil {
		t.Fatalf("点击规划失败：%v", err)
	}
	tt.Frame()

	// 提交：answers 正确、横幅关闭。
	if err := tt.Click("question-submit"); err != nil {
		t.Fatalf("提交失败：%v", err)
	}
	tt.Frame()
	var call protocol.ResolveQuestionRequest
	select {
	case call = <-fake.sent:
	case <-time.After(time.Second):
		t.Fatal("complete submission did not reach RPC")
	}
	if call.QuestionID != "qu1" || call.Answers["主题偏好？"] != "深色" {
		t.Fatalf("single answer: %+v", call.Answers)
	}
	if call.Answers["启用哪些模块？"] != "记忆,规划" {
		t.Fatalf("multi answer: %+v", call.Answers)
	}
	if ch.question != nil {
		t.Fatal("提交后横幅未关闭")
	}
	// 提交后横幅不再渲染。
	tt.Frame()
	if tt.HasText("主题偏好？") {
		t.Fatal("横幅仍在渲染")
	}
}

// TestWorkbenchHeader 头部工作台入口（PP-04 Task 6）：无工作台不渲染；
// SetWorkbench 后出现短路径与打开按钮。
func TestWorkbenchHeader(t *testing.T) {
	ch := New("")
	ch.SetWorkbench("")
	tt := ui.NewTester(ch.View, 900, 640)
	tt.Frame()
	if err := tt.Click("会话工具"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("工作台") {
		t.Fatal("未设置工作台不应渲染入口")
	}
	ch.SetWorkbench("/tmp/wb/mygo-pilot-ab12cd/sess-123")
	tt.Frame()
	if _, ok := tt.Find("workbench-open"); !ok {
		t.Fatal("打开按钮缺失")
	}
	if !tt.HasText("mygo-pilot-ab12cd/sess-123") {
		t.Fatal("短路径标签缺失")
	}
}
