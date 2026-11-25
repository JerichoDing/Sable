package term

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTerminalTrackViewIsReadOnlyAndKeepsUserTabs(t *testing.T) {
	p := &Page{
		tabs:  []*Tab{{err: errors.New("test terminal")}},
		agent: NewAgentOutputStore(),
		dir:   t.TempDir(),
	}
	p.agent.Start("session-1", "tool-1", "printf hi")
	p.agent.Finish("session-1", "tool-1", "hi", false, false, "")

	tt := ui.NewTester(p.View, 900, 600)
	tt.Frame()
	if !tt.HasText("用户终端") || !tt.HasText("Agent 输出") {
		t.Fatal("双轨切换器未渲染")
	}
	if err := tt.Click("term-track-1"); err != nil {
		t.Fatalf("切换 Agent 输出失败: %v", err)
	}
	tt.Frame()
	if p.Track() != 1 || !tt.HasText("Agent 命令输出") || !tt.HasText("printf hi") || !tt.HasText("hi") {
		t.Fatalf("Agent 输出视图未显示: track=%d", p.Track())
	}
	if len(p.tabs) != 1 {
		t.Fatalf("切换双轨不应改变用户 tab 数: %d", len(p.tabs))
	}
}
