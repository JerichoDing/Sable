package chat

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

// Regression for the screenshot: the editor's short line was bottom-aligned
// beside 28-DIP buttons and double horizontal spacing pushed its text right.
func TestComposerSingleLineAlignment(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{280, 900} {
			t.Run(fmt.Sprintf("%d/dark=%v", width, dark), func(t *testing.T) {
				ch := New("deepseek/flash")
				ch.client = newFakeClient()
				ch.sessionID = "fixture"
				ch.SetModels([]protocol.ModelInfo{{ID: "deepseek/flash", Name: "DeepSeek V4 Flash"}})
				tt := ui.NewTester(func(c *ui.Context) {
					ch.pal = theme.PaletteFor(c.Theme())
					ui.Column(c).Fill().Justify(ui.End).Children(func() { ch.inputRow(c, c.Theme()) })
				}, width, 160)
				tt.SetDark(dark)
				tt.Frame()
				check := func() {
					editor := auditInside(t, tt, "消息输入", float32(width), 160)
					plus := auditInside(t, tt, "添加", float32(width), 160)
					send := auditInside(t, tt, "发送", float32(width), 160)
					for _, button := range []ui.Rect{plus, send} {
						if math.Abs(float64(editor.Y+editor.H/2-button.Y-button.H/2)) > 0.5 {
							t.Fatalf("single-line centers differ: editor=%+v button=%+v", editor, button)
						}
					}
					if math.Abs(float64(editor.X-plus.X-plus.W-theme.Space2)) > 0.5 {
						t.Fatalf("duplicated left gap: editor=%+v plus=%+v", editor, plus)
					}
					if math.Abs(float64(send.X-editor.X-editor.W-theme.Space2)) > 0.5 {
						t.Fatalf("duplicated right gap: editor=%+v send=%+v", editor, send)
					}
				}
				check()
				snapshot := func(state string) {
					if dir := os.Getenv("COMPOSER_ALIGNMENT_SNAPSHOT_DIR"); dir != "" && width == 900 {
						f, err := os.Create(filepath.Join(dir, fmt.Sprintf("composer-%s-%v.png", state, dark)))
						if err != nil {
							t.Fatal(err)
						}
						defer f.Close()
						if err := png.Encode(f, tt.Image()); err != nil {
							t.Fatal(err)
						}
					}
				}
				snapshot("empty")
				if err := tt.Click("消息输入"); err != nil {
					t.Fatal(err)
				}
				tt.Type("你好，看看这张图片")
				tt.Frame()
				check()
				snapshot("typing")
				tt.Key(ui.Shift, ui.KeyEnter)
				tt.Type("第二行")
				tt.Frame()
				editor := auditInside(t, tt, "消息输入", float32(width), 160)
				plus := auditInside(t, tt, "添加", float32(width), 160)
				if editor.H <= theme.ComposerActionSize || math.Abs(float64(editor.Y+editor.H-plus.Y-plus.H)) > 0.5 {
					t.Fatalf("multiline actions must stay at bottom: editor=%+v plus=%+v", editor, plus)
				}
			})
		}
	}
}
