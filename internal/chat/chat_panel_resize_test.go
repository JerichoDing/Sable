package chat

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"image/png"
	"mygo-pilot/internal/theme"
	"os"
	"path/filepath"
	"testing"
)

func TestDetailResizeDragKeyboardAndReopen(t *testing.T) {
	ch := selectorFixture()
	ch.rightPanel = panelDetails
	ch.input = "preserve draft"
	var saved []float32
	ch.OnDetailWidthChanged = func(w float32) { saved = append(saved, w) }
	tt := ui.NewTester(func(c *ui.Context) { ch.ViewInShell(c, true) }, 1400, 700)
	r := auditInside(t, tt, "调整详情宽度", 1400, 700)
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	tt.Move(x-100, y)
	tt.Release(x-100, y)
	tt.Frame()
	if ch.PanelWidth() != 420 || len(saved) != 1 || saved[0] != 420 {
		t.Fatalf("drag width=%v saves=%v", ch.PanelWidth(), saved)
	}
	clickModel(t, tt, "调整详情宽度")
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if ch.PanelWidth() != 428 {
		t.Fatalf("left width=%v", ch.PanelWidth())
	}
	for i := 0; i < 30; i++ {
		tt.Key(0, ui.KeyLeft)
	}
	tt.Frame()
	if ch.PanelWidth() != theme.DetailPanelMaxWidth {
		t.Fatal("width escaped upper bound")
	}
	for i := 0; i < 40; i++ {
		tt.Key(0, ui.KeyRight)
	}
	tt.Frame()
	if ch.PanelWidth() != theme.DetailPanelWidth || ch.input != "preserve draft" {
		t.Fatal("resize lost minimum width or draft")
	}
	ch.SetDetailWidth(440)
	clickModel(t, tt, "关闭详情")
	clickModel(t, tt, "会话详情")
	if ch.PanelWidth() != 440 {
		t.Fatal("close/reopen lost preference")
	}
	if dir := os.Getenv("DETAIL_RESIZE_AUDIT_DIR"); dir != "" {
		for _, dark := range []bool{false, true} {
			tt.SetDark(dark)
			tt.Frame()
			tt.Advance(theme.ColorFade)
			tt.Frame()
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("details-resize-%v.png", dark)))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, tt.Image())
			_ = f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestDetailWidthBudgetDoesNotOverwritePreference(t *testing.T) {
	ch := selectorFixture()
	ch.rightPanel = panelDetails
	ch.SetDetailWidth(500)
	ch.SetDetailWidthLimit(370)
	if ch.PanelWidth() != 370 {
		t.Fatal("window budget ignored")
	}
	ch.SetDetailWidthLimit(700)
	if ch.PanelWidth() != 500 {
		t.Fatal("narrow window overwrote the wider preference")
	}
	ch.rightPanel = panelChanges
	if ch.PanelWidth() != theme.DetailPanelWidth {
		t.Fatal("details preference changed Changes width")
	}
}
