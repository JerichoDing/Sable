package messagequeue

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMessageQueueCutInMoveAndCancel(t *testing.T) {
	var promotedID string
	var movedFrom, movedTo = -1, -1
	var cancelledID string
	var cleared bool

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model: Model{
				Items: []Item{
					{ID: "q1", Preview: "补充单元测试"},
					{ID: "q2", Preview: "立刻停止并检查报错", HasImages: true, ImageCount: 1},
				},
			},
			OnInterruptPromote: func(id string) { promotedID = id },
			OnMove:             func(from, to int) { movedFrom, movedTo = from, to },
			OnCancel:           func(id string) { cancelledID = id },
			OnClearAll:         func() { cleared = true },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("插队执行 立刻停止并检查报错"); err != nil {
		t.Fatalf("%s: %v", "failed to click cut-in icon button", err)
	}
	if promotedID != "q2" {
		t.Fatalf("promotedID = %q, want q2", promotedID)
	}

	if err := tester.Click("上移排队消息 立刻停止并检查报错"); err != nil {
		t.Fatalf("%s: %v", "failed to move queued item up", err)
	}
	if movedFrom != 1 || movedTo != 0 {
		t.Fatalf("moved = (%d -> %d), want (1 -> 0)", movedFrom, movedTo)
	}

	if err := tester.Click("移除排队消息 补充单元测试"); err != nil {
		t.Fatalf("%s: %v", "failed to cancel queued item", err)
	}
	if cancelledID != "q1" {
		t.Fatalf("cancelledID = %q, want q1", cancelledID)
	}

	if err := tester.Click("清空排队消息"); err != nil {
		t.Fatalf("%s: %v", "failed to clear queue", err)
	}
	if !cleared {
		t.Fatal("expected cleared=true")
	}
}

func TestMessageQueueSteerAndPausedResume(t *testing.T) {
	var steeredID string
	var resumed bool

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model: Model{
				AutoPaused: true,
				Items: []Item{
					{ID: "q1", Preview: "补充边界条件"},
				},
			},
			OnSteerPromote: func(id string) { steeredID = id },
			OnResumeAuto:   func() { resumed = true },
		})
	}, 1024, 768)
	tester.Frame()

	if !tester.HasText("已暂停自动发送") {
		t.Fatal("expected paused badge")
	}
	if err := tester.Click("引导插入 补充边界条件"); err != nil {
		t.Fatalf("failed to click steer button: %v", err)
	}
	if steeredID != "q1" {
		t.Fatalf("steeredID = %q, want q1", steeredID)
	}
	if err := tester.Click("恢复自动发送排队消息"); err != nil {
		t.Fatalf("failed to click resume button: %v", err)
	}
	if !resumed {
		t.Fatal("expected resumed=true")
	}
}
