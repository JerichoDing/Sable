package chat

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestChatViewPolishSmoke 是 UI 打磨的渲染烟雾测试：窄窗（最小窗口宽）
// + 暗色主题 + 流式/工具/附件/长文各形态一帧渲染不炸、关键元素在。
func TestChatViewPolishSmoke(t *testing.T) {
	ch := New("openai/gpt-test")
	ch.SetModelMenu([]string{"openai/gpt-test", "anthropic/claude-test"})
	tt := ui.NewTester(ch.View, 880, 580)
	tt.SetDark(true)

	// 空态。
	tt.Frame()
	if welcome, ok := tt.Find("聊天欢迎区"); !ok || welcome.W <= 0 || welcome.H <= 0 {
		t.Fatal("empty conversation area is missing or collapsed")
	}

	// 用户消息（长文）+ 流式 assistant（工具运行中 + 正文）。
	long := ""
	for i := 0; i < 120; i++ {
		long += "这是一段比较长的用户消息用来验证气泡换行与限宽。"
	}
	m := &message{
		id:    2,
		model: "openai/gpt-test",
		at:    time.Now(),
		text:  "流式中的回答内容，包含 **粗体** 与代码 `x`。",
		tools: []*toolCall{{
			id: "t1", name: "bash", input: `{"command":"ls -la"}`, state: toolRunning,
		}},
	}
	ch.messages = append(ch.messages,
		&message{id: 1, mine: true, text: long, done: true,
			files: []attachment{{name: "notes.txt", content: "x"}}}, m)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("1 次工具调用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"gpt-test", "bash", "粗体", "notes.txt"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q", want)
		}
	}

	// 完成 + 展开工具详情；流式结束后重发可见。
	m.done = true
	m.tools[0].state = toolDone
	m.expandedToolID = m.tools[0].id
	m.tools[0].result = `{"ok":true}`
	tt.Frame()
	if !tt.HasText("ls -la") {
		t.Fatal("tool detail not rendered")
	}
	if !tt.HasText("重发") {
		t.Fatal("resend not visible after stream done")
	}

	// 待发送附件可移除，正文草稿保持。
	ch.pending = []attachment{{name: "a.go", content: "package main"}}
	ch.input = "看看这个文件"
	tt.Frame()
	if err := tt.Click("移除附件 a.go"); err != nil {
		t.Fatal(err)
	}
	if len(ch.pending) != 0 || ch.input != "看看这个文件" {
		t.Fatal("removing attachment changed the draft or retained the attachment")
	}

	// 明色主题再过一帧。
	tt.SetDark(false)
	tt.Frame()
}
