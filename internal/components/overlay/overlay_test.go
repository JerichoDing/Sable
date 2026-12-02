package overlay

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestModalHeaderActions(t *testing.T) {
	for _, dark := range []bool{false, true} {
		open, disabled, saves, closes := true, true, 0, 0
		tt := ui.NewTester(func(c *ui.Context) {
			Modal(c, &open, ModalOptions{Title: "编辑内容", OnSave: func() { saves++ }, SaveDisabled: disabled, OnClose: func() { closes++ }}, func() {
				ui.Text(c, "正文")
			})
		}, 420, 580)
		tt.SetDark(dark)
		tt.Frame()
		if b, ok := tt.Access("保存"); !ok || !b.Disabled {
			t.Fatal("save should be disabled")
		}
		disabled = false
		tt.Frame()
		if err := tt.Click("保存"); err != nil {
			t.Fatal(err)
		}
		if saves != 1 || !open {
			t.Fatal("save did not invoke its action")
		}
		if err := tt.Click("关闭弹窗"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if open || closes != 1 {
			t.Fatalf("close was not delivered once: open=%v closes=%d", open, closes)
		}
	}
}
