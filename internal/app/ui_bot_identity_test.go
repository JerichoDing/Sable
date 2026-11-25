package app

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

func botIdentityTester(w, h int, dark bool, view func(*ui.Context)) *ui.Tester {
	tt := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(theme.PaletteFor(c.Theme()).Bg).Padding(theme.Space2)
		view(c)
	}, w, h)
	tt.SetDark(dark)
	tt.Frame()
	return tt
}

func botIdentityRect(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing accessible element %q", label)
	}
	return r
}

func botIdentityPixel(c ui.Color) color.RGBA { return color.RGBA{R: c.R, G: c.G, B: c.B, A: c.A} }

func TestBotIdentityPointerKeyboardAndDisabled(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			first := BotIdentity{Key: "one", Name: "Ada", Main: true, Status: BotRunning}
			second := BotIdentity{Key: "two", Name: "Grace", Admin: true, Status: BotWaiting}
			blocked := BotIdentity{Key: "blocked", Name: "Blocked", Status: BotOffline}
			selected, clicks := "", 0
			tt := botIdentityTester(280, 260, dark, func(c *ui.Context) {
				for _, id := range []BotIdentity{first, second, blocked} {
					if botIdentityRow(c, id, selected == id.Key, id.Key == "blocked").Clicked() {
						selected = id.Key
						clicks++
					}
				}
			})
			tt.Key(0, ui.KeyTab)
			if !tt.Focused(first.AccessibleLabel()) {
				t.Fatal("first identity not keyboard reachable")
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if selected != "one" || clicks != 1 {
				t.Fatalf("Enter activation: selected=%q clicks=%d", selected, clicks)
			}
			botIdentityRect(t, tt, "bot-selected-one")
			tt.Key(0, ui.KeyTab)
			if !tt.Focused(second.AccessibleLabel()) {
				t.Fatal("second identity not keyboard reachable")
			}
			tt.Key(0, ui.KeySpace)
			tt.Frame()
			if selected != "two" || clicks != 2 {
				t.Fatalf("Space activation: selected=%q clicks=%d", selected, clicks)
			}
			tt.Key(0, ui.KeyTab)
			if tt.Focused(blocked.AccessibleLabel()) {
				t.Fatal("disabled identity entered focus order")
			}
			if err := tt.Click(blocked.AccessibleLabel()); err != nil {
				t.Fatal(err)
			}
			if clicks != 2 {
				t.Fatal("disabled identity handled pointer input")
			}
			if err := tt.Click(first.AccessibleLabel()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if selected != "one" || clicks != 3 {
				t.Fatalf("pointer activation: selected=%q clicks=%d", selected, clicks)
			}
		})
	}
}

func TestDSBotThemeKitAccentHover(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var p theme.Palette
		tt := botIdentityTester(280, 100, dark, func(c *ui.Context) {
			p = theme.PaletteFor(c.Theme())
			(&App{}).pillButton(c, nil, "Primary", p.Accent, p.OnAccent).Label("primary")
		})
		// NewTester initially renders light; SetDark intentionally animates the
		// existing kit button's color. Advance only the injected Tester clock.
		tt.Advance(theme.ColorFade)
		r := botIdentityRect(t, tt, "primary")
		x, y := int(r.X+r.W/2), int(r.Y+4)
		if got := tt.Image().RGBAAt(x, y); got != botIdentityPixel(p.Accent) {
			t.Fatalf("default accent=%v", got)
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(theme.ColorFade)
		if got := tt.Image().RGBAAt(x, y); got != botIdentityPixel(p.AccentHover) {
			t.Fatalf("hover accent=%v", got)
		}
	}
}

func TestBotIdentityInteractionPixels(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			id := BotIdentity{Key: "states", Name: "Ada", Status: BotRunning}
			selected, disabled := false, false
			tt := botIdentityTester(280, 100, dark, func(c *ui.Context) { botIdentityRow(c, id, selected, disabled) })
			p := theme.PaletteFor(&ui.Theme{Dark: dark})
			r := botIdentityRect(t, tt, id.AccessibleLabel())
			x, y := int(r.X+r.W-theme.Space4), int(r.Y+r.H-theme.Space2)
			plain := tt.Image().RGBAAt(x, y)
			if plain != botIdentityPixel(p.Bg) {
				t.Fatalf("default row not transparent: %v", plain)
			}
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			tt.Advance(theme.ColorFade)
			if got := tt.Image().RGBAAt(x, y); got != botIdentityPixel(p.Hover.Over(p.Bg)) {
				t.Fatalf("hover pixel=%v", got)
			}
			tt.Press(r.X+r.W/2, r.Y+r.H/2)
			if got := tt.Image().RGBAAt(x, y); got != botIdentityPixel(p.Press.Over(p.Bg)) {
				t.Fatalf("pressed layer did not replace hover: %v", got)
			}
			tt.Release(r.X+r.W/2, r.Y+r.H/2)
			tt.Move(279, 99)
			tt.Advance(theme.ColorFade)
			selected = true
			tt.Frame() // no clock advancement: selection must paint now
			if got := tt.Image().RGBAAt(x, y); got != botIdentityPixel(p.Press.Over(p.Bg)) {
				t.Fatalf("selection pixel=%v", got)
			}
			botIdentityRect(t, tt, "bot-selected-states")
			selected = false
			disabled = true
			tt.Frame()
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			tt.Advance(theme.ColorFade)
			if got := tt.Image().RGBAAt(x, y); got != plain {
				t.Fatalf("disabled row retained hover: %v", got)
			}
		})
	}
}

func TestBotIdentityFocusVisible(t *testing.T) {
	for _, dark := range []bool{false, true} {
		id := BotIdentity{Key: "focus", Name: "Ada", Status: BotWaiting}
		tt := botIdentityTester(280, 100, dark, func(c *ui.Context) { botIdentityRow(c, id, false, false) })
		r := botIdentityRect(t, tt, id.AccessibleLabel())
		before := append([]byte(nil), tt.Image().Pix...)
		tt.Key(0, ui.KeyTab)
		if !tt.Focused(id.AccessibleLabel()) {
			t.Fatal("Tab did not focus identity")
		}
		after := tt.Image()
		// Focus must change the row boundary, not merely its text or internal state.
		changed := 0
		for y := int(r.Y) - 4; y < int(r.Y+r.H)+4; y++ {
			for x := int(r.X) - 4; x < int(r.X+r.W)+4; x++ {
				if x >= int(r.X)+4 && x < int(r.X+r.W)-4 && y >= int(r.Y)+4 && y < int(r.Y+r.H)-4 {
					continue
				}
				i := after.PixOffset(x, y)
				if !bytes.Equal(before[i:i+4], after.Pix[i:i+4]) {
					changed++
				}
			}
		}
		if changed < 20 {
			t.Fatalf("dark=%v focus ring not visible: changed=%d", dark, changed)
		}
	}
}

func TestBotIdentityLongNameGeometryAndStatus(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{240, 320, 480} {
			for _, state := range []BotStatus{BotRunning, BotWaiting, BotFailed, BotOffline, "unknown"} {
				t.Run(fmt.Sprintf("%v/%d/%s", dark, width, state), func(t *testing.T) {
					id := BotIdentity{Key: "long", Name: strings.Repeat("长名字 Ada ", 25), Main: true, Admin: true, Status: state}
					tt := botIdentityTester(width, 120, dark, func(c *ui.Context) { botIdentityRow(c, id, true, false) })
					row := botIdentityRect(t, tt, id.AccessibleLabel())
					avatar := botIdentityRect(t, tt, "bot-avatar-long")
					name := botIdentityRect(t, tt, "bot-name-long")
					mark := botIdentityRect(t, tt, "bot-selected-long")
					status := botIdentityRect(t, tt, "bot-status-long")
					main := botIdentityRect(t, tt, "bot-main-long")
					admin := botIdentityRect(t, tt, "bot-admin-long")
					if row.W != float32(width)-2*theme.Space2 || row.H != theme.BotIdentityRowHeight {
						t.Fatalf("row geometry %+v", row)
					}
					if avatar.W != theme.BotAvatarSize || avatar.H != theme.BotAvatarSize {
						t.Fatalf("avatar distorted: %+v", avatar)
					}
					for _, r := range []ui.Rect{avatar, name, mark, status, main, admin} {
						if r.X < row.X || r.Y < row.Y || r.W <= 0 || r.H <= 0 || r.X+r.W > row.X+row.W+1 || r.Y+r.H > row.Y+row.H+1 {
							t.Errorf("content escaped row: content=%+v row=%+v", r, row)
						}
					}
					if name.X+name.W > mark.X || name.H > theme.ControlHeightRow {
						t.Fatalf("name overlaps marker or wraps: name=%+v marker=%+v", name, mark)
					}
					if main.X+main.W > admin.X || admin.X+admin.W > status.X {
						t.Fatal("role/state badges overlap")
					}
					if !strings.Contains(id.AccessibleLabel(), id.Name) || !strings.Contains(id.AccessibleLabel(), state.label()) {
						t.Fatal("a11y lost full name or non-color status")
					}
				})
			}
		}
	}
}

func TestBotIdentityStaticSVGAndDistinctSilhouettes(t *testing.T) {
	// Fixed local paths only: no user name interpolation, executable elements,
	// resource references, CSS, URL fetches or animation in the SVG assets.
	assets := []string{botFacePaths, botMainPaths, botAdminPaths, botRunningPaths, botWaitingPaths, botFailedPaths, botOfflinePaths, botSelectedPaths}
	seen := map[string]bool{}
	for _, paths := range assets {
		if seen[paths] {
			t.Fatal("identity/status silhouettes are duplicated")
		}
		seen[paths] = true
		d := xml.NewDecoder(strings.NewReader("<svg>" + paths + "</svg>"))
		for {
			tok, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			el, ok := tok.(xml.StartElement)
			if !ok {
				continue
			}
			switch el.Name.Local {
			case "svg", "path", "rect", "circle":
			default:
				t.Fatalf("unsafe SVG element %s", el.Name.Local)
			}
			for _, a := range el.Attr {
				switch a.Name.Local {
				case "d", "x", "y", "width", "height", "rx", "cx", "cy", "r":
				default:
					t.Fatalf("unexpected SVG attribute %s", a.Name.Local)
				}
			}
		}
	}
	// Monochrome raster comparison verifies that distinct source paths really
	// remain distinguishable, not just differently spelled SVG strings.
	var images [][]byte
	for _, icon := range []*ui.SVG{iconBotFace, iconBotMain, iconBotAdmin, iconBotRunning, iconBotWaiting, iconBotFailed, iconBotOffline, iconBotSelected} {
		tt := botIdentityTester(40, 40, false, func(c *ui.Context) { ui.Icon(c, icon).Size(24, 24).TextColor(theme.PaletteFor(c.Theme()).Text) })
		img := tt.Image()
		ink := 0
		for y := 8; y < 32; y++ {
			for x := 8; x < 32; x++ {
				if img.RGBAAt(x, y).R < 150 {
					ink++
				}
			}
		}
		if ink < 10 {
			t.Fatal("empty or invisible identity icon")
		}
		for _, prior := range images {
			if bytes.Equal(prior, img.Pix) {
				t.Fatal("two roles/states render identically without color")
			}
		}
		images = append(images, append([]byte(nil), img.Pix...))
	}
}

func TestBotIdentityUnknownStatusAndEmptyName(t *testing.T) {
	id := BotIdentity{Key: "missing", Status: BotStatus("future-state")}
	tt := botIdentityTester(280, 120, false, func(c *ui.Context) { botIdentityRow(c, id, false, false) })
	if !strings.Contains(id.AccessibleLabel(), "未命名 Bot") || !strings.Contains(id.AccessibleLabel(), "状态未知") {
		t.Fatalf("invented identity/status: %q", id.AccessibleLabel())
	}
	botIdentityRect(t, tt, id.AccessibleLabel())
}

func TestBotIdentityGallery(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt := botIdentityTester(360, 380, dark, func(c *ui.Context) {
			for i, status := range []BotStatus{BotRunning, BotWaiting, BotFailed, BotOffline} {
				id := BotIdentity{Key: fmt.Sprint(i), Name: []string{"Ada · 主助手", "Grace · 管理员", "Lin · 校对", "Sam · 离线"}[i], Main: i == 0, Admin: i == 1, Status: status}
				botIdentityRow(c, id, i == 0, i == 3)
			}
			botStatusLine(c, "tool", BotWaiting, "等待用户审批后才会执行")
		})
		botIdentityRect(t, tt, "bot-status-tool")
		// Opt-in snapshots; never write PNG into the source checkout.
		if dir := os.Getenv("DSBOT_SNAPSHOT_DIR"); dir != "" {
			cwd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			rel, err := filepath.Rel(filepath.Clean(filepath.Join(cwd, "../..")), dir)
			if err != nil || !filepath.IsAbs(dir) || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
				t.Fatal("DSBOT_SNAPSHOT_DIR must be absolute and outside source checkout")
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, fmt.Sprintf("dsbot-identity-%v.png", dark))
			writeBotIdentityPNG(t, path, tt.Image())
			t.Log(path)
		}
	}
}

func writeBotIdentityPNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
