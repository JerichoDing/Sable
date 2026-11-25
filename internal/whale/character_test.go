package whale

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

func TestRandomLookStableAndValid(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		seed := fmt.Sprint("身份-", i)
		look := RandomLook(seed)
		if look != RandomLook(seed) {
			t.Fatal("random look is not stable")
		}
		if _, ok := NormalizeLook(look); !ok {
			t.Fatalf("invalid random look: %+v", look)
		}
		if look.Shape == "whale" {
			t.Fatal("random icon should use the screenshot pool")
		}
		seen[look.Shape] = true
	}
	if len(seen) != len(Shapes)-1 {
		t.Fatalf("unreachable shapes: %v", seen)
	}
	if _, ok := NormalizeLook(Look{Shape: "unknown"}); ok {
		t.Fatal("accepted unknown shape")
	}
	if _, ok := NormalizeLook(Look{Color: "#invalid"}); ok {
		t.Fatal("accepted invalid hex")
	}
	look, ok := NormalizeLook(Look{Shape: " STAR ", Color: " #12ABEF "})
	if !ok || look.Shape != "star" || look.Color != "#12abef" {
		t.Fatalf("normalize=%+v/%v", look, ok)
	}
}

func TestCharacterLookReusesTextureAndAnimation(t *testing.T) {
	look := Look{Shape: "whale", Color: "red"}
	var own *local
	tt := ui.NewTester(func(c *ui.Context) {
		e := View(c, Options{Size: 100, Look: look, State: Working})
		own = ui.Local(e, "whale", func() local { return local{} })
	}, 100, 100)
	bitmap, started := own.texture.bitmap, own.started
	first := own.texture.character
	tt.Advance(120 * time.Millisecond)
	look = Look{Shape: "star", Color: "aurora"}
	tt.Frame()
	if own.texture.bitmap != bitmap || own.started != started {
		t.Fatal("look change replaced texture or reset motion")
	}
	if own.texture.character == first || !own.texture.paint.Gradient {
		t.Fatal("shape/gradient change did not render")
	}
	look.Color = "#123456"
	tt.SetDark(true)
	tt.Frame()
	if own.texture.paint.Gradient || own.texture.paint.Color != ui.Hex("#123456") {
		t.Fatal("custom color was remapped or gradient stayed cached")
	}
}

func TestReferenceCharacterHolesAndPreview(t *testing.T) {
	for _, shape := range Shapes {
		ch := characterFor(shape.ID)
		if len(ch.eyes) != 2 || ch.bounds.W <= 0 || ch.bounds.H <= 0 {
			t.Fatalf("bad geometry %s", shape.ID)
		}
		var tex texture
		pal := theme.PaletteFor(ui.LightTheme())
		tex.image(200, pal, eyePose{pair: rest, blink: 1, bounds: ch.eyeBounds}, ch, pal.CharacterPaint("green"))
		for _, eye := range ch.eyes {
			x, y := int(eye[0]*2), int(eye[1]*2)
			if tex.output.RGBAAt(x, y).A != 0 {
				t.Fatalf("%s eye is not transparent", shape.ID)
			}
		}
	}
	if dir := os.Getenv("CHARACTER_PREVIEW_DIR"); dir != "" {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Background(theme.PaletteFor(c.Theme()).Bg).Children(func() {
				for row := 0; row < 3; row++ {
					ui.Row(c).Children(func() {
						for _, shape := range Shapes[row*5 : min(row*5+5, len(Shapes))] {
							ui.Column(c.Key(shape.ID)).Size(120, 120).Center().Children(func() {
								View(c, Options{Size: 90, Look: Look{Shape: shape.ID, Color: "green"}})
								ui.Text(c, shape.Label).FontSize(theme.FontCaption).TextColor(theme.PaletteFor(c.Theme()).Text)
							})
						}
					})
				}
			})
		}, 600, 360)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, "character-shapes.png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}
