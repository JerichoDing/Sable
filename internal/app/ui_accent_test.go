package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

func TestAccentSelectionPersistsAndReachesNativeTheme(t *testing.T) {
	a := newDialogTestApp()
	a.settingsOpen, a.settingsTab = true, "appearance"
	path := filepath.Join(t.TempDir(), "settings.json")
	a.settingsStore = settings.NewStore(path)
	if err := a.settingsStore.Save(settings.Settings{DefaultModel: "test/model"}); err != nil {
		t.Fatal(err)
	}
	var inherited theme.Palette
	tt := ui.NewTester(func(c *ui.Context) {
		a.view(c)
		inherited = theme.PaletteFor(c.Theme())
	}, 880, 580)
	tt.Frame()
	if err := tt.Click("强调色：玫红"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	s, err := a.settingsStore.Load()
	if err != nil || s.Accent != "#ec2f6b" || s.DefaultModel != "test/model" {
		t.Fatalf("settings=%+v err=%v", s, err)
	}
	if a.pal.Accent != ui.Hex("#ec2f6b") || inherited != a.pal {
		t.Fatal("custom palette not inherited")
	}
	if err := tt.Click("深色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pal.Accent != ui.Hex("#ff5a7a") || inherited != a.pal {
		t.Fatal("dark preset not inherited")
	}
	if err := tt.Click("自定义强调色"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Hex"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("#123456")
	tt.Frame()
	if a.accent != "#123456" || a.pal.Accent != ui.Hex("#123456") || inherited != a.pal {
		t.Fatalf("custom picker did not apply: %q", a.accent)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.settingsOpen {
		t.Fatal("picker Escape closed the whole settings dialog")
	}
	if err := tt.Click("强调色：跟随主题"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.accent != "" || a.pal != theme.PaletteFor(ui.DarkTheme(), "") {
		t.Fatal("reset failed")
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("强调色：钴蓝"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.accent != "" || a.appearanceError == "" {
		t.Fatal("failed save changed active accent")
	}
}
