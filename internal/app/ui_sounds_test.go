package app

import (
	"errors"
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/components/audio"
	"mygo-pilot/internal/notification"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/theme"
	"path/filepath"
	"testing"
	"time"
)

type testClickPlayer struct {
	events []audio.Event
	err    error
	closed bool
}

func (p *testClickPlayer) Play(ev audio.Event) error {
	p.events = append(p.events, ev)
	return p.err
}

func (p *testClickPlayer) Close() error {
	p.closed = true
	return nil
}

func TestUIClickSoundDefaultOffPersistAuditionAndClose(t *testing.T) {
	store := settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	// Legacy settings without ClickSounds field must safely default to OFF.
	if err := store.Save(settings.Settings{DefaultModel: "retained"}); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.ClickSounds {
		t.Fatalf("legacy settings should default ClickSounds=false, got %+v err=%v", loaded, err)
	}

	now := time.Unix(1000, 0)
	player := &testClickPlayer{}
	a := &App{
		settingsStore: store,
		clickAudio:    audio.New(player, audio.Options{Enabled: false, MinInterval: 35 * time.Millisecond, Now: func() time.Time { return now }}),
	}
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ui.Column(c).Fill().Children(func() { a.clickSoundRows(c) })
	}, 800, 320)
	tt.Frame()

	// Turning ON must persist, enable immediately, and NOT auto-play a double sound on the toggle itself.
	if err := tt.Click("界面点击音效开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.clickSounds || !a.clickAudio.Enabled() {
		t.Fatal("enabling click sounds did not take effect immediately")
	}
	if len(player.events) != 0 {
		t.Fatalf("toggle itself should stay silent to avoid double-play, got %v", player.events)
	}
	persisted, err := store.Load()
	if err != nil || !persisted.ClickSounds || persisted.DefaultModel != "retained" {
		t.Fatalf("ClickSounds did not persist cleanly: %+v err=%v", persisted, err)
	}

	// Explicit audition plays exactly once.
	if err := tt.Click("试听界面点击音效"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(player.events) != 1 || player.events[0] != audio.EventPress {
		t.Fatalf("audition played %v, want [press]", player.events)
	}

	// Audio device error surfaces gracefully without blocking UI.
	player.err = errors.New("no output device")
	if err := tt.Click("试听界面点击音效"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.clickAudioError == "" || !tt.HasText("点击音效暂不可用") {
		t.Fatalf("expected non-blocking error banner, got %q", a.clickAudioError)
	}
	player.err = nil

	// Turning OFF immediately suppresses new Play calls and persists false.
	if err := tt.Click("界面点击音效开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.clickSounds || a.clickAudio.Enabled() {
		t.Fatal("disabling click sounds did not suppress immediately")
	}
	now = now.Add(time.Second)
	_ = a.clickAudio.Play(audio.EventPress)
	if len(player.events) != 2 {
		t.Fatalf("disabled service still emitted audio: %v", player.events)
	}
	persisted, err = store.Load()
	if err != nil || persisted.ClickSounds {
		t.Fatalf("ClickSounds=false did not persist: %+v err=%v", persisted, err)
	}

	a.closeClickAudio()
	if !player.closed {
		t.Fatal("closeClickAudio did not close underlying player")
	}
}

func TestUICompletionSoundSettingsAndAudition(t *testing.T) {
	a := &App{settingsStore: settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))}
	if err := a.settingsStore.Save(settings.Settings{DefaultModel: "retained"}); err != nil {
		t.Fatal(err)
	}
	var played []string
	a.sounds = notification.New(func(kind string, _ float64) error { played = append(played, kind); return nil })
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ui.Column(c).Fill().Children(func() { a.completionSoundRows(c) })
	}, 800, 600)
	tt.Frame()
	if err := tt.Click("任务声音总开关"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("试听成功提醒"); err != nil {
		t.Fatal(err)
	}
	if len(played) != 1 || played[0] != "succeeded" {
		t.Fatal("preview did not play selected sound")
	}
	a.runFinished(chat.RunCompletion{Outcome: "succeeded"})
	if len(played) != 1 {
		t.Fatal("disabled completion played")
	}
	if err := tt.Click("任务声音总开关"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("失败提醒开关"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("任务声音音量"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyHome)
	s, err := a.settingsStore.Load()
	if err != nil || s.CompletionSound == nil || !s.CompletionSound.Enabled || s.CompletionSound.Failure || s.CompletionSound.Volume != 0 || s.DefaultModel != "retained" {
		t.Fatalf("preferences=%+v err=%v", s, err)
	}
	reopened := &App{completionSound: s.CompletionSound}
	if reopened.soundPreferences().Volume != 0 {
		t.Fatal("mute did not survive restart")
	}
}
