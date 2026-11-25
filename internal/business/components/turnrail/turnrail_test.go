package turnrail

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func sampleTurns() []Turn {
	return []Turn{
		{ID: "t1", TurnNumber: 1, MessageIndex: 0, Prompt: "分析 Proma 的视觉设计亮点", Detail: "已整理 Turn Rail 与时段问候。"},
		{ID: "t2", TurnNumber: 2, MessageIndex: 2, Prompt: "对比 EverMe 的记忆中心与诊断工具", Detail: "EverMe 采用暖纸色调与脱敏诊断包。"},
		{ID: "t3", TurnNumber: 3, MessageIndex: 4, Prompt: "将这些亮点集成到 Sable", Busy: true},
	}
}

func TestTurnRailHiddenWhenFewerThanTwoTurns(t *testing.T) {
	st := NewState()
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model: Model{Key: "rail", Turns: sampleTurns()[:1], ActiveIndex: 0},
			State: &st,
		})
	}, 420, 320)
	tt.Frame()
	if _, ok := tt.Find("消息轮次导航"); ok {
		t.Fatal("single-turn conversation should not render Turn Rail")
	}
}

func TestTurnRailClickJumpAndPreviewCard(t *testing.T) {
	st := NewState()
	var jumped Turn
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model: Model{Key: "rail", Turns: sampleTurns(), ActiveIndex: 0},
			State: &st,
			OnJump: func(turn Turn) {
				jumped = turn
			},
		})
	}, 420, 320)
	tt.Frame()

	if _, ok := tt.Find("消息轮次导航"); !ok {
		t.Fatal("expected Turn Rail root to render")
	}
	if _, ok := tt.Find("轮次预览"); ok {
		t.Fatal("preview card should not show before hover or focus")
	}

	targetLabel := "第 2 轮：对比 EverMe 的记忆中心与诊断工具"
	if err := tt.Click(targetLabel); err != nil {
		t.Fatalf("click turn 2 mark: %v", err)
	}
	tt.Frame()
	if jumped.ID != "t2" || jumped.MessageIndex != 2 {
		t.Fatalf("jumped = %+v, want t2 (index 2)", jumped)
	}
	if _, ok := tt.Find("轮次预览"); !ok {
		t.Fatal("preview card should appear when turn mark is hovered/focused")
	}
	if !tt.HasText("EverMe 采用暖纸色调与脱敏诊断包。") {
		t.Fatal("preview card should show assistant detail excerpt")
	}
}

func TestTurnRailKeyboardNavigation(t *testing.T) {
	st := NewState()
	st.FocusIndex = 0
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model: Model{Key: "rail", Turns: sampleTurns(), ActiveIndex: 0},
			State: &st,
		})
	}, 420, 320)
	tt.Frame()
	tt.Frame()

	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Frame()
	if st.PreviewIndex != 1 {
		t.Fatalf("after KeyDown previewIndex = %d, want 1", st.PreviewIndex)
	}

	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	tt.Frame()
	if st.PreviewIndex != 2 {
		t.Fatalf("after KeyEnd previewIndex = %d, want 2", st.PreviewIndex)
	}
	if !tt.HasText("回复中…") {
		t.Fatal("busy turn preview should surface streaming status")
	}

	tt.Key(0, ui.KeyHome)
	tt.Frame()
	tt.Frame()
	if st.PreviewIndex != 0 {
		t.Fatalf("after KeyHome previewIndex = %d, want 0", st.PreviewIndex)
	}
}
