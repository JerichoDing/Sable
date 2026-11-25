package chat

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

func TestComposerAddMenuPlacementAndKeyboard(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{280, 420} {
			t.Run(fmt.Sprintf("%d/%v", width, dark), func(t *testing.T) {
				ch := New("")
				ch.input = "保留草稿"
				tt := ui.NewTester(func(c *ui.Context) {
					ch.pal = theme.PaletteFor(c.Theme())
					ui.Column(c).Fill().Justify(ui.End).Children(func() { ch.inputRow(c, c.Theme()) })
				}, width, 300)
				tt.SetDark(dark)
				tt.Frame()
				if err := tt.Click("添加"); err != nil {
					t.Fatal(err)
				}
				// Assert the settled geometry after the entrance, not its scaled first frame.
				tt.Advance(2 * theme.MotionSlow)
				tt.Frame()
				panel := auditInside(t, tt, "添加菜单", float32(width), 300)
				plus := auditInside(t, tt, "添加", float32(width), 300)
				if panel.W != theme.ComposerAddMenuWidth || math.Abs(float64(plus.Y-panel.Y-panel.H-theme.Space2)) > 0.5 {
					t.Fatalf("incorrect menu width or gap: panel=%+v plus=%+v", panel, plus)
				}
				previousBottom := panel.Y + theme.MenuPadding + theme.MenuBorderWidth
				for _, label := range []string{"添加文件", "添加图片", "@bot / 引用文件"} {
					row := auditInside(t, tt, label, float32(width), 300)
					if row.H != theme.MenuRowHeight || row.Y < previousBottom || row.X < panel.X || row.X+row.W > panel.X+panel.W {
						t.Fatalf("menu row clipped or overlapping: %s %+v", label, row)
					}
					previousBottom = row.Y + row.H
				}
				if _, ok := tt.Find("粘贴图片"); ok {
					t.Fatal("duplicate paste image item should not appear in composer add menu")
				}
				if panel.Y+panel.H > plus.Y || panel.X != plus.X {
					t.Fatalf("menu detached from trigger: panel=%+v plus=%+v", panel, plus)
				}
				ch.composer.picking = true
				tt.Frame()
				if err := tt.Click("@bot / 引用文件"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if ch.input != "保留草稿" || !ch.composer.plusOpen {
					t.Fatal("disabled row activated")
				}
				ch.composer.picking = false
				tt.Frame()
				row, _ := tt.Find("添加图片")
				tt.Move(row.X+row.W/2, row.Y+row.H/2)
				tt.Advance(theme.ColorFade)
				tt.Frame()
				if dir := os.Getenv("COMPOSER_MENU_SNAPSHOT_DIR"); dir != "" && width == 420 {
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("composer-menu-%v.png", dark)))
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if err := png.Encode(f, tt.Image()); err != nil {
						t.Fatal(err)
					}
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				if ch.composer.plusOpen || ch.input != "保留草稿" {
					t.Fatal("dismiss changed draft or kept popup open")
				}
				if err := tt.Click("添加"); err != nil {
					t.Fatal(err)
				}
				tt.ClickAt(float32(width)-theme.Space2, theme.Space2)
				tt.Frame()
				if ch.composer.plusOpen || ch.input != "保留草稿" {
					t.Fatal("outside click did not dismiss without altering draft")
				}
				if err := tt.Click("添加"); err != nil {
					t.Fatal(err)
				}
				tt.Key(0, ui.KeyDown)
				tt.Key(0, ui.KeyDown)
				tt.Key(0, ui.KeyEnter)
				tt.Frame()
				if ch.composer.plusOpen || ch.input == "保留草稿" || len(ch.messages) > 0 {
					t.Fatalf("keyboard reference action failed: draft=%q open=%v", ch.input, ch.composer.plusOpen)
				}
			})
		}
	}
}

func TestComposerPlusRotationOnDismissAndReducedMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprintf("reduced=%v", reduced), func(t *testing.T) {
			ch := New("")
			ch.input = "保留草稿"
			tt := ui.NewTester(func(c *ui.Context) {
				ch.pal = theme.PaletteFor(c.Theme())
				ui.Column(c).Fill().Justify(ui.End).Children(func() { ch.inputRow(c, c.Theme()) })
			}, 420, 300)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			if err := tt.Click("添加"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(theme.MotionSlow * 2)
			tt.Frame()
			r, ok := tt.Find("添加")
			if !ok {
				t.Fatal("missing composer button")
			}
			// The dark glyph is sampled separately from the animating pale
			// button background, so this checks the icon's rotation itself.
			mask := func() []byte {
				img := tt.Image()
				cx, cy := int(r.X+r.W/2), int(r.Y+r.H/2)
				out := make([]byte, 0, int(theme.IconSmall*theme.IconSmall))
				for y := cy - int(theme.IconSmall/2); y < cy+int(theme.IconSmall/2); y++ {
					for x := cx - int(theme.IconSmall/2); x < cx+int(theme.IconSmall/2); x++ {
						p := img.RGBAAt(x, y)
						if p.R < 145 && p.G < 145 && p.B < 145 {
							out = append(out, 1)
						} else {
							out = append(out, 0)
						}
					}
				}
				return out
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			first := mask()
			tt.Advance(theme.ColorFade / 2)
			tt.Frame()
			mid := mask()
			tt.Advance(theme.MotionSlow)
			tt.Frame()
			end := mask()
			if reduced {
				if !bytes.Equal(first, end) || !bytes.Equal(mid, end) {
					t.Fatal("rotation continued with reduced motion")
				}
			} else if bytes.Equal(first, end) || bytes.Equal(mid, end) {
				t.Fatal("icon did not rotate over time")
			}
			if ch.composer.plusOpen || ch.input != "保留草稿" {
				t.Fatal("dismissal changed the draft or left the menu open")
			}
		})
	}
}

func TestComposerMentionRowFeedbackAndSelection(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, reduced := range []bool{false, true} {
			ch := New("")
			selected := false
			tt := ui.NewTester(func(c *ui.Context) {
				ch.pal = theme.PaletteFor(c.Theme())
				ui.Column(c).Fill().Background(ch.pal.Bg).Children(func() {
					if ch.composerMenuRow(c, "候选", selected).Clicked() {
						selected = true
					}
				})
			}, 240, 100)
			tt.SetDark(dark)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			r, ok := tt.Find("候选")
			if !ok {
				t.Fatal("mention row missing")
			}
			x, y := int(r.X+r.W-theme.Space3), int(r.Y+r.H/2)
			before := tt.Image().RGBAAt(x, y)
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			tt.Advance(theme.ColorFade * 2)
			tt.Frame()
			if before == tt.Image().RGBAAt(x, y) {
				t.Fatalf("hover feedback missing, dark=%v reduced=%v", dark, reduced)
			}
			if err := tt.Click("候选"); err != nil {
				t.Fatal(err)
			}
			if !selected {
				t.Fatal("feedback prevented selecting the mention")
			}
		}
	}
}
