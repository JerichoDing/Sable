package gallery

import (
	"bytes"
	"go/parser"
	"go/token"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components/audio"
	"mygo-pilot/internal/components/code"
	"mygo-pilot/internal/components/feedback"
	"mygo-pilot/internal/components/input"
	"mygo-pilot/internal/components/motion"
	"mygo-pilot/internal/components/overlay"
	"mygo-pilot/internal/theme"
)

type spyAudioPlayer struct {
	events []audio.Event
}

func (s *spyAudioPlayer) Play(e audio.Event) error {
	s.events = append(s.events, e)
	return nil
}
func (s *spyAudioPlayer) Close() error { return nil }

func TestFoundationComponentsBehaviorAndSound(t *testing.T) {
	spy := &spyAudioPlayer{}
	now := time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC)
	svc := audio.New(spy, audio.Options{Enabled: true, MinInterval: time.Millisecond, Now: func() time.Time { now = now.Add(50 * time.Millisecond); return now }})
	st := NewState(svc)
	st.LoaderOn = false // keep frames settled when testing interactions

	tt := ui.NewTester(st.View, 920, 2200)
	tt.Frame()

	// Primary button click increments count and emits EventPulse.
	if err := tt.Click("主操作"); err != nil {
		t.Fatalf("click primary: %v", err)
	}
	tt.Frame()
	if st.Clicks != 1 {
		t.Fatalf("clicks = %d, want 1", st.Clicks)
	}
	if len(spy.events) != 1 || spy.events[0] != audio.EventPulse {
		t.Fatalf("expected EventPulse, got %+v", spy.events)
	}

	// Soft button and AvatarStack fire click callbacks cleanly.
	if err := tt.Click("柔和按钮"); err != nil {
		t.Fatalf("click soft button: %v", err)
	}
	tt.Frame()
	if st.Clicks != 2 {
		t.Fatalf("clicks after soft button = %d, want 2", st.Clicks)
	}
	if err := tt.Click("6 sources"); err != nil {
		t.Fatalf("click avatar stack: %v", err)
	}
	tt.Frame()
	if st.Clicks != 3 {
		t.Fatalf("clicks after avatar stack = %d, want 3", st.Clicks)
	}

	// Disabled button does not trigger click or sound.
	beforeEvents := len(spy.events)
	_ = tt.Click("禁用按钮")
	tt.Frame()
	if st.Clicks != 3 || len(spy.events) != beforeEvents {
		t.Fatalf("disabled button must not fire click or sound: clicks=%d events=%+v", st.Clicks, spy.events)
	}

	// Tabs switch updates active tab and emits EventTick.
	if err := tt.Click("令牌"); err != nil {
		t.Fatalf("click tab: %v", err)
	}
	tt.Frame()
	if st.ActiveTab != "tokens" {
		t.Fatalf("ActiveTab = %q, want tokens", st.ActiveTab)
	}

	// Radio group (Card, Row, and Tiles) switches cleanly.
	if err := tt.Click("完整方案"); err != nil {
		t.Fatalf("click radio card: %v", err)
	}
	tt.Frame()
	if st.RadioVal != "full" {
		t.Fatalf("RadioVal = %q, want full", st.RadioVal)
	}
	if err := tt.Click("Five (full case)"); err != nil {
		t.Fatalf("click radio row: %v", err)
	}
	tt.Frame()
	if st.RadioRowVal != "five" {
		t.Fatalf("RadioRowVal = %q, want five", st.RadioRowVal)
	}
	if err := tt.Click("横向排布"); err != nil {
		t.Fatalf("click radio tile: %v", err)
	}
	tt.Frame()
	if st.RadioTileVal != "row" {
		t.Fatalf("RadioTileVal = %q, want row", st.RadioTileVal)
	}

	// Form Card submit & InputWithAction submit.
	if err := tt.Click("保存表单"); err != nil {
		t.Fatalf("click form submit: %v", err)
	}
	tt.Frame()
	if st.FormSaved != 1 || st.FormDirty {
		t.Fatalf("FormSaved=%d FormDirty=%v", st.FormSaved, st.FormDirty)
	}
	if err := tt.Click("立即连接"); err != nil {
		t.Fatalf("click inline action: %v", err)
	}
	tt.Frame()
	if st.InlineSaved != "https://www.beautifului.dev" {
		t.Fatalf("InlineSaved=%q", st.InlineSaved)
	}

	// DropdownButton opens Popover filter menu and selects choice.
	if err := tt.Click("状态过滤"); err != nil {
		t.Fatalf("open dropdown popover: %v", err)
	}
	tt.Frame()
	if !st.PopoverOpen || !tt.HasText("SIGNAL STRENGTH") {
		t.Fatal("dropdown filter popover did not open")
	}
	if err := tt.Click("Needs review"); err != nil {
		t.Fatalf("click filter choice: %v", err)
	}
	tt.Frame()
	if st.FilterChoice != "weak" || st.PopoverOpen {
		t.Fatalf("FilterChoice=%q PopoverOpen=%v", st.FilterChoice, st.PopoverOpen)
	}

	// Structured Modal and ConfirmDialog open and handle actions.
	if err := tt.Click("结构化 Modal"); err != nil {
		t.Fatalf("open structured modal: %v", err)
	}
	tt.Frame()
	if !st.ModalOpen || !tt.HasText("components/overlay/Modal.go") {
		t.Fatal("structured modal did not open")
	}
	if err := tt.Click("关闭弹窗"); err != nil {
		t.Fatalf("close structured modal: %v", err)
	}
	tt.Frame()
	if st.ModalOpen {
		t.Fatal("structured modal did not close")
	}

	if err := tt.Click("确认弹窗"); err != nil {
		t.Fatalf("open confirm dialog: %v", err)
	}
	tt.Frame()
	if !st.ConfirmOpen {
		t.Fatal("confirm dialog did not open")
	}
	if err := tt.Click("确认重置"); err != nil {
		t.Fatalf("confirm reset: %v", err)
	}
	tt.Frame()
	if !st.Confirmed || st.ConfirmOpen {
		t.Fatalf("Confirmed=%v ConfirmOpen=%v", st.Confirmed, st.ConfirmOpen)
	}

	// NumericInput increment respects step and bounds.
	if err := tt.Click("增加 圆角数值"); err != nil {
		t.Fatalf("click numeric inc: %v", err)
	}
	tt.Frame()
	if st.NumValue != 14 {
		t.Fatalf("NumValue = %v, want 14", st.NumValue)
	}

	// Disclosure toggles body visibility.
	if !tt.HasText("展开后的嵌套内容行") {
		t.Fatal("disclosure should start expanded")
	}
	if err := tt.Click("可折叠详情区"); err != nil {
		t.Fatalf("toggle disclosure: %v", err)
	}
	tt.Frame()
	if tt.HasText("展开后的嵌套内容行") {
		t.Fatal("disclosure body should collapse on click")
	}

	// Code copy invokes OnCopy with raw source.
	if err := tt.Click("复制代码"); err != nil {
		t.Fatalf("click copy code: %v", err)
	}
	tt.Frame()
	if !strings.Contains(st.CopiedRaw, "func greet") {
		t.Fatalf("copied raw source missing expected body: %q", st.CopiedRaw)
	}

	// Dialog opens and closes via Escape.
	if err := tt.Click("打开弹窗"); err != nil {
		t.Fatalf("open dialog: %v", err)
	}
	tt.Frame()
	if !st.DialogOpen || !tt.HasText("基础弹窗容器") {
		t.Fatal("dialog did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.DialogOpen {
		t.Fatal("Escape did not close dialog")
	}
}

func TestPixelLoaderStopsFramesWhenInactiveOrReducedMotion(t *testing.T) {
	active := true
	tt := ui.NewTester(func(c *ui.Context) {
		feedback.PixelLoader(c, feedback.PixelLoaderOptions{Key: "p", Variant: feedback.PixelDrive, Active: active})
	}, 80, 80)
	tt.Frame()
	if !tt.FramePending() {
		t.Fatal("active Drive PixelLoader should request animation frames")
	}

	// ReduceMotion freezes animation cleanly.
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("ReduceMotion PixelLoader must not schedule animation frames")
	}

	// Inactive stops scheduling frames even with normal motion.
	tt.SetPreferences(ui.Preferences{ReduceMotion: false})
	active = false
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("inactive PixelLoader must not schedule animation frames")
	}
}

func TestFeedbackMicroIndicatorsStopFramesWhenInactiveOrReducedMotion(t *testing.T) {
	active := true
	tt := ui.NewTester(func(c *ui.Context) {
		col := ui.RGB(228, 70, 78)
		feedback.StatusPulseDot(c, feedback.StatusPulseOptions{Key: "dot", Color: col, Live: active, Halo: true})
		feedback.EqualizerBars(c, active, col)
		feedback.StreamCaret(c, active, col)
	}, 120, 40)
	tt.Frame()
	if !tt.FramePending() {
		t.Fatal("active feedback indicators should request animation frames")
	}

	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("ReduceMotion feedback indicators must not schedule animation frames")
	}

	tt.SetPreferences(ui.Preferences{ReduceMotion: false})
	active = false
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("inactive feedback indicators must not schedule animation frames")
	}
}

func TestListRowsSkeletonAndStaticDotFrameBudget(t *testing.T) {
	count, builds := 3, 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		ui.Column(c).Fill().Children(func() {
			feedback.ListRowsSkeleton(c, "rows", count).Label("占位行")
			feedback.StatusPulseDot(c, feedback.StatusPulseOptions{Key: "static", Live: false, Halo: true})
		})
	}, 320, 240)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if rows, ok := tt.Find("占位行"); !ok || rows.H != 3*theme.SessionRowHeight+2*theme.Space2 {
		t.Fatalf("skeleton row budget: %+v", rows)
	}
	assertIdle := func() {
		t.Helper()
		before, image := builds, bytes.Clone(tt.Image().Pix)
		tt.Advance(2 * theme.ShimmerPeriod)
		if tt.FramePending() || builds != before || !bytes.Equal(image, tt.Image().Pix) {
			t.Fatal("static feedback changed or asked for another frame")
		}
	}
	assertIdle()
	tt.SetPreferences(ui.Preferences{})
	// Advance the simulated clock to the middle of a sweep, not its rest period.
	phase := time.Duration(tt.Now().UnixNano()) % theme.ShimmerPeriod
	tt.Advance((theme.ShimmerSweep/2 - phase + theme.ShimmerPeriod) % theme.ShimmerPeriod)
	tt.Frame()
	if !tt.FramePending() {
		t.Fatal("mounted skeleton did not resume its sweep")
	}
	for _, count = range []int{0, -1} {
		tt.Frame()
		if rows, _ := tt.Find("占位行"); rows.H != 0 {
			t.Fatalf("empty skeleton reserved height %v", rows.H)
		}
		assertIdle() // the remaining dot is not live, even under normal motion
	}
}

func TestStylePopoverPanelKeepsNativeSelectAttachmentAndKeys(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		value := "A"
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Justify(ui.End).AlignItems(ui.End).Padding(theme.Space4).Children(func() {
				sel := ui.SelectBase(c.Key("native-select"), &value)
				anchor := sel.Trigger.Size(80, theme.ControlHeightRow).Label("锚点").AutoFocus()
				sel.Popup(func(panel ui.Element) {
					panel.AttachTo(anchor, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, theme.Space2, 0)
					overlay.StylePopoverPanel(c, panel, theme.Space1).Width(160).Label("原生选单")
					for _, v := range []string{"A", "B"} {
						sel.Item(v).Height(theme.MenuRowHeight).Children(func() { ui.Text(c, v) })
					}
				})
			})
		}, 320, 200)
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Key(0, ui.KeyDown)
		tt.Advance(2 * theme.MotionSlow)
		tt.Frame() // Find reads the last built accessibility rect, not a paint-only pose.
		anchor, _ := tt.Find("锚点")
		panel, ok := tt.Find("原生选单")
		if !ok || panel.X+panel.W != anchor.X+anchor.W || panel.Y+panel.H+theme.Space2 != anchor.Y || !tt.Focused("锚点") || tt.FramePending() {
			t.Fatalf("reduced=%v: style moved the native anchor/focus or did not settle: anchor=%+v panel=%+v", reduced, anchor, panel)
		}
		tt.Key(0, ui.KeyEnd)
		tt.Key(0, ui.KeyEnter)
		if _, open := tt.Find("原生选单"); open || value != "B" || !tt.Focused("锚点") {
			t.Fatalf("reduced=%v: native selection was lost: %q", reduced, value)
		}
	}
}

func TestDropdownKeyboardSkipsDecorationsAndSoundsOnce(t *testing.T) {
	open, actions := false, 0
	spy := &spyAudioPlayer{}
	now := time.Unix(100, 0)
	sound := audio.New(spy, audio.Options{Enabled: true, Now: func() time.Time { now = now.Add(time.Second); return now }})
	tt := ui.NewTester(func(c *ui.Context) {
		overlay.DropdownButton(c, &open, overlay.DropdownButtonOptions{Key: "tools", Label: "操作", Sound: sound}, func(panel ui.Element) {
			overlay.MenuSection(c, "第一组")
			overlay.MenuItem(c, overlay.MenuItemOptions{Label: "常规", Shortcut: "⌘C", Sound: sound}).AutoFocus()
			overlay.MenuDivider(c)
			overlay.MenuSection(c, "第二组")
			overlay.MenuItem(c, overlay.MenuItemOptions{Label: "不可用", Disabled: true, Sound: sound, OnClick: func() { t.Fatal("disabled item ran") }})
			overlay.MenuItem(c, overlay.MenuItemOptions{Label: "移除", Danger: true, Sound: sound, OnClick: func() { actions++; open = false }})
		})
	}, 320, 240)
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyDown)
	if !tt.Focused("移除") || len(spy.events) != 1 || spy.events[0] != audio.EventPress {
		t.Fatalf("roving focus must skip inert rows and stay silent: %v", spy.events)
	}
	tt.Key(0, ui.KeyEnter)
	if open || actions != 1 || !tt.Focused("操作") || len(spy.events) != 2 || spy.events[1] != audio.EventRelease {
		t.Fatalf("activation lost focus or fired twice: open=%v actions=%d sound=%v", open, actions, spy.events)
	}
	tt.Key(0, ui.KeySpace)
	tt.Key(0, ui.KeyEscape)
	if open || !tt.Focused("操作") || actions != 1 || len(spy.events) != 3 {
		t.Fatalf("Escape should only dismiss and restore focus: open=%v sound=%v", open, spy.events)
	}
}

func TestCodeCopyAcknowledgesAndExpiresWithoutAnotherInput(t *testing.T) {
	const source = "  value\n"
	tt := ui.NewTester(func(c *ui.Context) {
		code.CodeView(c, code.CodeOptions{Key: "copy", Source: source, ShowCopy: true})
	}, 320, 160)
	if err := tt.Click("复制代码"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != source || !tt.HasText("已复制") {
		t.Fatal("copy must write the unmodified source before showing confirmation")
	}
	if notices := tt.Announcements(); len(notices) != 1 || notices[0] != "已复制" {
		t.Fatalf("unexpected confirmation announcements: %v", notices)
	}
	tt.Advance(theme.CopyFeedbackHold)
	if tt.HasText("已复制") || tt.FramePending() {
		t.Fatal("copy confirmation outlived its deadline")
	}
}

func TestSelectEscapeClosesAndReturnsFocus(t *testing.T) {
	val := "a"
	tt := ui.NewTester(func(c *ui.Context) {
		input.Select(c, &val, input.SelectOptions{
			Key:   "sel-esc",
			Label: "模式选择",
			Options: []input.SelectOption{
				{Value: "a", Label: "选项 A"},
				{Value: "b", Label: "选项 B"},
			},
		})
	}, 320, 220)
	tt.Frame()
	if err := tt.Click("模式选择"); err != nil {
		t.Fatalf("open select: %v", err)
	}
	tt.Frame()
	if !tt.HasText("选项 B") {
		t.Fatal("select popup did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("选项 B") {
		t.Fatal("Escape did not dismiss select popup")
	}
	if !tt.Focused("模式选择") {
		t.Fatal("Escape did not restore focus to select trigger")
	}
}

func TestColorFadeResetsOnColorThemeSwitch(t *testing.T) {
	preset := "default"
	var got ui.Color
	tt := ui.NewTester(func(c *ui.Context) {
		base := *c.Theme()
		p := theme.PaletteFor(&base, "", preset)
		theme.UseAccent(&base, p)
		c.SetTheme(&base)
		b := ui.Box(c.Key("fade-box")).Size(40, 40)
		got = motion.ColorFade(c, b, "bg", p.Card)
		b.Background(got)
	}, 120, 120)
	tt.Frame()
	first := got
	preset = "ocean"
	tt.Frame()
	expected := theme.PaletteFor(ui.LightTheme(), "", "ocean").Card
	if got != expected || got == first {
		t.Fatalf("ColorFade must snap immediately on ColorTheme switch: got=%v want=%v first=%v", got, expected, first)
	}
}

func TestParseUnifiedDiffTracksLineNumbersAndCounts(t *testing.T) {
	lines, adds, dels := code.ParseUnifiedDiff(sampleDiff)
	if adds != 3 || dels != 2 {
		t.Fatalf("adds=%d dels=%d, want 3/2", adds, dels)
	}
	if len(lines) < 6 {
		t.Fatalf("expected parsed diff lines, got %d", len(lines))
	}
}

// TestFoundationImportBoundary enforces the one-way dependency rule:
// internal/components must never import app, chat, team, services, protocol or business.
func TestFoundationImportBoundary(t *testing.T) {
	root := filepath.Join("..")
	forbidden := []string{
		"mygo-pilot/internal/app",
		"mygo-pilot/internal/chat",
		"mygo-pilot/internal/team",
		"mygo-pilot/internal/services",
		"mygo-pilot/internal/protocol",
		"mygo-pilot/internal/business",
		"mygo-pilot/internal/uimotion", // compatibility only: the foundation owns motion
	}
	fset := token.NewFileSet()
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range file.Imports {
			pkg := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range forbidden {
				if pkg == bad || strings.HasPrefix(pkg, bad+"/") {
					t.Errorf("%s imports forbidden package %s", path, pkg)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestFoundationGallerySnapshots(t *testing.T) {
	dir := os.Getenv("BUI_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		dark bool
		w, h int
	}{
		{"foundation-light-normal", false, 960, 1280},
		{"foundation-dark-normal", true, 960, 1280},
		{"foundation-light-narrow", false, 440, 1380},
		{"foundation-dark-narrow", true, 440, 1380},
	} {
		st := NewState(nil)
		st.LoaderOn = false
		tt := ui.NewTester(st.View, tc.w, tc.h)
		tt.SetDark(tc.dark)
		tt.Frame()
		out := filepath.Join(dir, tc.name+".png")
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		_ = f.Close()
	}
}
