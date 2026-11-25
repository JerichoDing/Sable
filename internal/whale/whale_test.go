package whale

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

func TestLivelyIdleSleepsUntilNextKeyframe(t *testing.T) {
	id := ""
	var wait time.Duration
	for i := 0; i < 1000; i++ {
		candidate := fmt.Sprintf("bot-%d", i)
		f := pose(Idle, 0, true, Lively, candidate)
		if !f.moving && f.next > time.Second {
			id, wait = candidate, f.next
			break
		}
	}
	if id == "" {
		t.Fatal("could not find an idle hold fixture")
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			View(c, Options{Size: 64, Live: true, Motion: Lively, ID: id})
		})
	}, 100, 100)
	tt.Frame()
	before := append([]byte(nil), tt.Image().Pix...)
	tt.Advance(wait - time.Millisecond)
	if !bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("idle hold changed before the next keyframe")
	}
	tt.Advance(time.Millisecond + 4*theme.WhaleFrameInterval)
	if bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("idle animation did not wake after its next keyframe")
	}
}

func TestOffscreenLivelyAvatarDoesNotSchedulePaints(t *testing.T) {
	paints := 0
	var own *local
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(*ui.Painter, ui.Rect) { paints++ }).Children(func() {
			ui.Scroll(c).Fill().Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					ui.Box(c).Height(300).Shrink(0)
					e := View(c, Options{Size: 64, Live: true, Motion: Lively, ID: "offscreen"})
					own = ui.Local(e, "whale", func() local { return local{} })
				})
			})
		})
	}, 120, 100)
	tt.Frame()
	paints = 0
	tt.Advance(10 * time.Second)
	if paints != 0 || own.texture.ready {
		t.Fatalf("offscreen avatar requested %d paints", paints)
	}
	tt.Scroll(60, 50, 0, 300)
	tt.Frame()
	if !own.texture.ready {
		t.Fatal("avatar did not render after scrolling into view")
	}
}

func TestTrackWakeHonorsStaticAndMovingKeyframeIntervals(t *testing.T) {
	shifted := theme.WhalePose{X: 1, SX: 1, SY: 1}
	track := theme.WhaleTrack{Duration: time.Second, Frames: []theme.WhaleKeyframe{
		{At: 0, Pose: rest}, {At: .25, Pose: rest}, {At: .5, Pose: shifted}, {At: .75, Pose: shifted}, {At: 1, Pose: rest},
	}}
	for _, tc := range []struct {
		at     time.Duration
		moving bool
		next   time.Duration
	}{
		{0, false, 250 * time.Millisecond},
		{250 * time.Millisecond, true, 0},
		{500 * time.Millisecond, false, 250 * time.Millisecond},
		{750 * time.Millisecond, true, 0},
		{time.Second, false, 250 * time.Millisecond},
	} {
		moving, next := trackWake(track, tc.at)
		if moving != tc.moving || next != tc.next {
			t.Fatalf("at %v got (%v, %v), want (%v, %v)", tc.at, moving, next, tc.moving, tc.next)
		}
	}
}

func TestIdleTrackWakeDoesNotSkipPoseChanges(t *testing.T) {
	tracks := []theme.WhaleTrack{theme.WhaleBlinkIdle, theme.WhaleFidgetHop, theme.WhaleFidgetSway, theme.WhaleFidgetStretch, theme.WhaleFidgetLook}
	for _, track := range tracks {
		for at := time.Duration(0); at < track.Duration; at += 37 * time.Millisecond {
			moving, next := trackWake(track, at)
			if moving {
				continue
			}
			if next <= 0 {
				t.Fatalf("track at %v has no next wake", at)
			}
			start, _ := sample(track, at, 0)
			end, _ := sample(track, at+next-time.Nanosecond, 0)
			if start != end {
				t.Fatalf("track changed during scheduled hold at %v through %v", at, at+next)
			}
		}
	}
}

func TestSourceKeyframesAndFiniteAnimations(t *testing.T) {
	// Independent values from styles.js, including fill-box percentage semantics.
	cases := []struct {
		state          State
		at             time.Duration
		y, rot, sx, sy float64
	}{
		{Working, 480 * time.Millisecond, -.04, -5, 1, 1},
		{Thinking, 1100 * time.Millisecond, -.03, 7, 1, 1},
		{Searching, 500 * time.Millisecond, -.05, -1, 1, 1},
		{Alert, 260 * time.Millisecond, -.14, 0, .96, 1.05},
		{Done, 239400 * time.Microsecond, 0, 0, 1.12, .88},
	}
	for _, tc := range cases {
		f := pose(tc.state, tc.at, false, Normal, "")
		got := []float64{f.body.Y, f.body.Rotate, f.body.SX, f.body.SY}
		want := []float64{tc.y, tc.rot, tc.sx, tc.sy}
		for i := range want {
			if math.Abs(got[i]-want[i]) > 1e-6 {
				t.Fatalf("%s: got %v want %v", tc.state, got, want)
			}
		}
	}
	for _, tc := range []struct {
		s State
		d time.Duration
	}{{Alert, 2600 * time.Millisecond}, {Done, 1800 * time.Millisecond}} {
		f := pose(tc.s, tc.d, false, Normal, "")
		if f.moving || f.body != rest {
			t.Fatalf("%s did not settle: %+v", tc.s, f)
		}
	}
	if !pose(Alert, 3*time.Second, true, Lively, "").moving {
		t.Fatal("lively alert must repeat")
	}
}

func TestWhalePokeIsolationAndReducedMotion(t *testing.T) {
	var a, b *local
	disabled := false
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Padding(theme.Space5).Children(func() {
			ea := View(c.Key("a"), Options{Size: 100, Pokeable: true, Label: "第一只鲸鱼", Disabled: disabled})
			eb := View(c.Key("b"), Options{Size: 100, Pokeable: true, Label: "第二只鲸鱼"})
			a = ui.Local(ea, "whale", func() local { return local{} })
			b = ui.Local(eb, "whale", func() local { return local{} })
		})
	}, 260, 150)
	if err := tt.Click("第一只鲸鱼"); err != nil {
		t.Fatal(err)
	}
	if a.poked.IsZero() || !b.poked.IsZero() {
		t.Fatal("poke leaked between instances")
	}
	before := append([]byte(nil), tt.Image().Pix...)
	tt.Advance(440 * time.Millisecond)
	if bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("poke did not animate")
	}
	tt.Advance(400 * time.Millisecond)
	after := append([]byte(nil), tt.Image().Pix...)
	tt.Advance(time.Second)
	if !bytes.Equal(after, tt.Image().Pix) {
		t.Fatal("poke did not stop")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	old := a.poked
	if err := tt.Click("第一只鲸鱼"); err != nil {
		t.Fatal(err)
	}
	if a.poked != old {
		t.Fatal("reduce motion accepted poke")
	}
	tt.SetPreferences(ui.Preferences{})
	disabled = true
	tt.Frame()
	if err := tt.Click("第一只鲸鱼"); err != nil {
		t.Fatal(err)
	}
	if a.poked != old {
		t.Fatal("disabled accepted poke")
	}
}

func TestWhalePokeStopsWhenQuietIsSelected(t *testing.T) {
	motion := Normal
	var state *local
	tt := ui.NewTester(func(c *ui.Context) {
		e := View(c, Options{Size: 100, Pokeable: true, Label: "角色", Motion: motion})
		state = ui.Local(e, "whale", func() local { return local{} })
	}, 120, 120)
	if err := tt.Click("角色"); err != nil {
		t.Fatal(err)
	}
	if state.poked.IsZero() {
		t.Fatal("poke did not start")
	}
	tt.Advance(theme.WhalePoke.Duration / 4)
	motion = Quiet
	tt.Frame()
	if !state.poked.IsZero() {
		t.Fatal("quiet did not cancel the in-flight poke")
	}
	motion = Normal
	tt.Frame()
	if !state.poked.IsZero() {
		t.Fatal("cancelled poke resumed")
	}
}

func TestRunningMotionRespondsToPreferenceChanges(t *testing.T) {
	motion := Normal
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, Options{Size: 100, State: Working, Motion: motion, Live: true, ID: "running-bot"})
	}, 120, 120)
	tt.Frame()
	before := append([]byte(nil), tt.Image().Pix...)
	tt.Advance(theme.WhaleBob.Duration / 3)
	tt.Frame()
	if bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("running Bot did not animate")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	still := append([]byte(nil), tt.Image().Pix...)
	tt.Advance(theme.WhaleBob.Duration / 3)
	tt.Frame()
	if !bytes.Equal(still, tt.Image().Pix) {
		t.Fatal("system reduced motion did not stop the running Bot")
	}
	motion = Quiet
	tt.SetPreferences(ui.Preferences{})
	tt.Frame()
	before = append([]byte(nil), tt.Image().Pix...)
	tt.Advance(theme.WhaleBob.Duration / 3)
	tt.Frame()
	if bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("quiet preference incorrectly stopped the running status motion")
	}
}

func TestMotionPreferenceNormalizesStoredValues(t *testing.T) {
	for _, tc := range []struct {
		value string
		mode  Motion
		write string
	}{
		{"", Normal, "normal"}, {"normal", Normal, "normal"}, {"quiet", Quiet, "quiet"},
		{"lively", Lively, "lively"}, {"invalid", Normal, "normal"},
	} {
		if got := MotionPreference(tc.value); got != tc.mode || got.Preference() != tc.write {
			t.Fatalf("motion %q = %v / %q", tc.value, got, got.Preference())
		}
	}
}

func TestWhaleHolesAndReducedState(t *testing.T) {
	for _, dark := range []bool{false, true} {
		state := Idle
		tt := ui.NewTester(func(c *ui.Context) {
			p := theme.PaletteFor(c.Theme())
			ui.Box(c).Fill().Background(p.Warning).Children(func() { View(c, Options{Size: 100, State: state, Live: true}) })
		}, 100, 100)
		tt.SetDark(dark)
		tt.Frame()
		image := tt.Image()
		// Hole center shows precisely the same arbitrary background as the corner.
		if image.RGBAAt(72, 48) != image.RGBAAt(0, 0) {
			t.Fatalf("dark=%v eye is not transparent", dark)
		}
		if image.RGBAAt(53, 45) == image.RGBAAt(0, 0) {
			t.Fatal("body did not render")
		}
		still := append([]byte(nil), image.Pix...)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		state = Working
		tt.Frame()
		tt.Advance(480 * time.Millisecond)
		if !bytes.Equal(still, tt.Image().Pix) {
			t.Fatal("reduced state changed pose")
		}
		// Optional artifacts for a source/native visual comparison; no wall clock.
		if dir := os.Getenv("WHALE_PREVIEW_DIR"); dir != "" {
			name := "light"
			if dark {
				name = "dark"
			}
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, "whale-"+name+".png"))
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
}

func TestWhaleRunCompletionAndRestart(t *testing.T) {
	state := Working
	var own *local
	tt := ui.NewTester(func(c *ui.Context) {
		e := View(c, Options{State: state})
		own = ui.Local(e, "whale", func() local { return local{} })
	}, 64, 64)
	tt.Advance(100 * time.Millisecond)
	state = Idle
	tt.Frame()
	if own.settled.IsZero() {
		t.Fatal("run completion missed squash")
	}
	tt.Advance(240 * time.Millisecond)
	state = Searching
	tt.Frame()
	if !own.settled.IsZero() || own.started != tt.Now() {
		t.Fatal("new state did not cancel settle/restart clock")
	}
}

func TestWhaleStateRendering(t *testing.T) {
	states := []State{Idle, Thinking, Searching, Working, Sending, Orbit, Waiting, Alert, Done}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Background(theme.PaletteFor(c.Theme()).Bg).Children(func() {
			for _, state := range states {
				ui.Box(c.Key(string(state))).Size(120, 120).Padding(10).Children(func() { View(c, Options{Size: 100, State: state}) })
			}
		})
	}, 1080, 120)
	tt.Advance(480 * time.Millisecond)
	tt.Frame()
	img := tt.Image()
	for i, state := range states[1:] {
		same := true
		for y := 0; y < 120 && same; y++ {
			for x := 0; x < 120; x++ {
				if img.RGBAAt(x, y) != img.RGBAAt((i+1)*120+x, y) {
					same = false
					break
				}
			}
		}
		if same {
			t.Fatalf("%s rendered identically to idle", state)
		}
	}
	if dir := os.Getenv("WHALE_PREVIEW_DIR"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "native.png"))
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

func TestWhaleTextureAndHoverLifecycle(t *testing.T) {
	var own *local
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Padding(20).Children(func() {
			e := View(c, Options{Size: 100, Live: true, Pet: true, Pokeable: true, Label: "鲸鱼"})
			own = ui.Local(e, "whale", func() local { return local{} })
		})
	}, 160, 160)
	bitmap := own.texture.bitmap
	r, ok := tt.Find("鲸鱼")
	if !ok {
		t.Fatal("missing whale")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(90 * time.Millisecond)
	if own.texture.eye.happy != 0 {
		t.Fatal("happy eyes ignored source delay")
	}
	tt.Advance(300 * time.Millisecond)
	if own.texture.eye.happy < .99 {
		t.Fatal("hover did not close happy eyes")
	}
	if own.texture.bitmap != bitmap {
		t.Fatal("eye motion allocated a new texture")
	}
	tt.Move(159, 159)
	tt.Advance(time.Second)
	if own.texture.eye.happy != 0 || own.texture.eye.blink != 1 {
		t.Fatal("hover exit did not restore eyes")
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyEnter)
	if own.poked.IsZero() {
		t.Fatal("keyboard did not poke whale")
	}
}
