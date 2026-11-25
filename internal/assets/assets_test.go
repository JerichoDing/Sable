package assets

import (
	"bytes"
	"image"
	"io/fs"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestModelIdentityResolution(t *testing.T) {
	for _, tc := range []struct {
		id, provider string
		dark         bool
		want         string
	}{
		{"gateway/gpt-5.1-codex-mini", "gateway", false, "gpt-5.1-codex-mini"},
		{"gateway/GPT-6-sol", "gateway", false, "gpt-6"},
		{"deepseek-proxy/claude-sonnet-4", "deepseek-proxy", true, "claude_dark"},
		{"custom/kimigemini", "custom", false, "kimigemini"},
		{"ark-coding-plan/k3", "ark-coding-plan", false, "moonshot"},
		{"openai/o3-mini", "openai", true, "gpt_dark"},
		{"my-o123-model", "custom", false, "default"},
		{"unknown-model", "kimi-coding", true, "moonshot"},
		{"", "", true, "default"},
		{"custom/qwen3.7", "custom", true, "qwen_dark"},
		{"custom/new-model", "custom", false, "default"},
	} {
		t.Run(tc.id+tc.provider, func(t *testing.T) {
			if got := modelPath(tc.id, tc.provider, tc.dark); got != "models/"+tc.want+".png" {
				t.Fatalf("model logo = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestProviderUsesIdentityNotProtocolOrURLSubstring(t *testing.T) {
	for _, tc := range []struct{ provider, url, want string }{
		{"anthropic", "https://api.deepseek.com/anthropic", "deepseek"},
		{"anthropic-compatible", "https://gateway.example/anthropic", "default"},
		{"custom", "https://api.openai.com.evil.example/v1", "default"},
		{"custom", "https://example.com/?url=https://api.openai.com", "default"},
		{"custom", "https://api.moonshot.cn/anthropic", "moonshot"},
		{"openai-responses", "https://api.xiaomimimo.com/v1", "xiaomi"},
		{"qwen-token-plan", "https://proxy.example", "qwen"},
		{"unknown", "", "default"},
	} {
		if got := providerPath(tc.provider, tc.url, false); got != "models/"+tc.want+".png" {
			t.Errorf("provider %q URL %q: got %s, want %s", tc.provider, tc.url, got, tc.want)
		}
	}
}

// Imported image formats must decode in the native renderer, including WebP
// and 16-bit PNG; valid but transparent placeholders are not usable logos.
func TestEmbeddedArtworkDecodesAndIsVisible(t *testing.T) {
	err := fs.WalkDir(files, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		visible := false
		bounds := img.Bounds()
		for y := bounds.Min.Y; y < bounds.Max.Y && !visible; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				_, _, _, a := img.At(x, y).RGBA()
				if a > 0 {
					visible = true
					break
				}
			}
		}
		if !visible {
			t.Errorf("%s is a transparent placeholder", path)
		}
		if bitmap(path) == nil {
			t.Errorf("%s has no native bitmap", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range modelRules {
		for _, dark := range []bool{false, true} {
			if _, err := files.ReadFile(themedPath(r.name, dark)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, name := range providerLogos {
		if _, err := files.ReadFile(themedPath(name, false)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTrayFrameBadgesAndRotation(t *testing.T) {
	frame0, tmpl0 := TrayFrame(0, false, TrayBadgeNone)
	if !tmpl0 || len(frame0) == 0 {
		t.Fatalf("expected non-empty template frame for TrayBadgeNone")
	}
	frame5, tmpl5 := TrayFrame(5, false, TrayBadgeNone)
	if !tmpl5 || bytes.Equal(frame0, frame5) {
		t.Fatalf("expected rotated tray frame step 5 to differ from step 0")
	}
	// 30 steps completes one 120° symmetric cycle, so step 30 matches step 0.
	frame30, _ := TrayFrame(30, false, TrayBadgeNone)
	if !bytes.Equal(frame0, frame30) {
		t.Fatalf("expected step 30 to wrap around to step 0")
	}

	for _, tc := range []struct {
		badge   TrayBadge
		wantCol [3]uint8
	}{
		{TrayBadgeCompleted, [3]uint8{0x22, 0xC5, 0x5E}},
		{TrayBadgeAction, [3]uint8{0xEF, 0x44, 0x44}},
		{TrayBadgeError, [3]uint8{0xF5, 0x9E, 0x0B}},
		{TrayBadgeOffline, [3]uint8{0x8E, 0x8E, 0x93}},
	} {
		data, isTemplate := TrayFrame(3, true, tc.badge)
		if isTemplate {
			t.Fatalf("badge %v must not use monochrome template mode", tc.badge)
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("decode badge %v frame: %v", tc.badge, err)
		}
		r, g, b, a := img.At(35, 35).RGBA()
		if a == 0 || uint8(r>>8) != tc.wantCol[0] || uint8(g>>8) != tc.wantCol[1] || uint8(b>>8) != tc.wantCol[2] {
			t.Fatalf("badge %v pixel at (35,35) = (%d,%d,%d,%d), want %v", tc.badge, r>>8, g>>8, b>>8, a>>8, tc.wantCol)
		}
	}
}

func TestVortexStatesAndClickPulse(t *testing.T) {
	state := VortexIdle
	clicked := 0
	tt := ui.NewTester(func(c *ui.Context) {
		Vortex(c.Key("vortex-hero"), VortexOptions{
			Size:        88,
			State:       state,
			Interactive: true,
			Label:       "Sable 旋涡图标",
			OnClick:     func() { clicked++ },
		})
	}, 160, 160)
	tt.Frame()
	idleImg := tt.Image()

	// Click triggers tactile press + 120° pulse rotation + inner ripple + sheen sweep.
	if err := tt.Click("Sable 旋涡图标"); err != nil {
		t.Fatalf("click vortex icon: %v", err)
	}
	if clicked != 1 {
		t.Fatalf("expected OnClick to fire once, got %d", clicked)
	}
	tt.Advance(120 * time.Millisecond)
	pulseImg := tt.Image()
	if imagesEqual(idleImg, pulseImg) {
		t.Fatalf("expected click pulse frame at 120ms to differ from resting idle image")
	}

	// Switch to working state and verify continuous rotation advances frames.
	state = VortexWorking
	tt.Advance(2 * time.Second)
	workImg1 := tt.Image()
	tt.Advance(180 * time.Millisecond)
	workImg2 := tt.Image()
	if imagesEqual(workImg1, workImg2) {
		t.Fatalf("expected working vortex state to rotate across frames")
	}
}

func TestDockHIGMarginsAndPulseFrames(t *testing.T) {
	base := DockIcon()
	img, _, err := image.Decode(bytes.NewReader(base))
	if err != nil {
		t.Fatalf("decode DockIcon: %v", err)
	}
	// Apple macOS HIG requires outer margin around the 824/1024 squircle to be transparent.
	if _, _, _, a := img.At(4, 4).RGBA(); a != 0 {
		t.Fatalf("expected outer HIG margin at (4,4) to be transparent, got alpha=%d", a)
	}
	if _, _, _, a := img.At(128, 128).RGBA(); a == 0 {
		t.Fatalf("expected center of DockIcon to be opaque")
	}

	frames := DockPulseFrames()
	if len(frames) != DockPulseFrameCount {
		t.Fatalf("expected %d dock pulse frames, got %d", DockPulseFrameCount, len(frames))
	}
	if bytes.Equal(frames[0], frames[len(frames)-1]) {
		t.Fatalf("expected active pulse frame 0 to differ from final resting DockIcon frame")
	}
}

func imagesEqual(a, b image.Image) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	bounds := a.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r1, g1, b1, a1 := a.At(x, y).RGBA()
			r2, g2, b2, a2 := b.At(x, y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				return false
			}
		}
	}
	return true
}
