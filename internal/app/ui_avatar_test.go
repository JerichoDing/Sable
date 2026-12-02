package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/services/settings"
	"sable/internal/term"
	"sable/internal/theme"
	"sable/internal/whale"
)

func TestAvatarPickerPersistsOnlySelectedSession(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := &App{accent: "#4d6bfe", term: term.NewPage(t.TempDir())}
		root := t.TempDir()
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		a.chat = a.sessionManager.Open(root, "first", nil)
		a.chats[0] = a.chat
		a.chats[1] = a.sessionManager.Open(root, "second", nil)
		untouched := a.chats[1].AvatarLook()
		path := filepath.Join(t.TempDir(), "settings.json")
		a.settingsStore = settings.NewStore(path)
		if err := a.settingsStore.Save(settings.Settings{Accent: a.accent, DefaultModel: "keep/model"}); err != nil {
			t.Fatal(err)
		}
		tt := ui.NewTester(func(c *ui.Context) {
			a.pal = theme.PaletteFor(c.Theme(), a.accent)
			ui.Column(c).Fill().Padding(theme.Space4).Background(a.pal.Bg).Children(func() { a.avatarAppearanceRow(c) })
		}, 480, 640)
		tt.SetDark(dark)
		tt.Frame()
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		}
		click("更换角色")
		click("角色颜色：绿色")
		click("角色形状：四角星")
		want := whale.Look{Shape: "star", Color: "green"}
		if a.chat.AvatarLook() != want || a.chats[1].AvatarLook() != untouched {
			t.Fatal("selected session did not change independently")
		}
		s, err := a.settingsStore.Load()
		if err != nil {
			t.Fatal(err)
		}
		if s.SessionCharacters[root]["first"].Shape != want.Shape || s.SessionCharacters[root]["first"].Color != want.Color || s.AvatarShape != "" || s.AvatarColor != "" || s.Accent != a.accent || s.DefaultModel != "keep/model" {
			t.Fatalf("bad persistence: %+v", s)
		}
		// Optional review artifact, taken after real picker interactions.
		if dir := os.Getenv("CHARACTER_PREVIEW_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			name := "character-picker-light.png"
			if dark {
				name = "character-picker-dark.png"
			}
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, tt.Image())
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		click("随机一个")
		random := a.chat.AvatarLook()
		if random.Shape == want.Shape || random.Shape == "whale" {
			t.Fatal("random action did not change icon")
		}
		tt.Frame()
		if a.chat.AvatarLook() != random {
			t.Fatal("redraw rerolled avatar")
		}
		s, err = a.settingsStore.Load()
		if err != nil {
			t.Fatal(err)
		}
		restored, ok := whale.NormalizeLook(whale.Look{Shape: s.SessionCharacters[root]["first"].Shape, Color: s.SessionCharacters[root]["first"].Color})
		if !ok || restored != random {
			t.Fatal("restart would reroll avatar")
		}
		fresh := a.sessionManager.Open(root, "", a.chat)
		if fresh.AvatarLook() != untouched || fresh.RolePurpose() != "" {
			t.Fatal("new session inherited another session's character")
		}
		restarted := &App{sessionCharacters: s.SessionCharacters}
		restoredManager := chat.NewManager(nil, restarted.newChat, nil)
		if restoredManager.Inspect(root, "first").AvatarLook() != random || restoredManager.Open(root, "second", nil).AvatarLook() != untouched {
			t.Fatal("reopening history lost independent appearance")
		}
		click("使用鲸鱼")
		if a.chat.AvatarLook().Shape != "whale" || a.chat.AvatarLook().Color != random.Color {
			t.Fatal("shape reset changed color")
		}
		click("自定义角色颜色")
		click("Hex")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("#123abc")
		tt.Frame()
		if a.chat.AvatarLook().Color != "#123abc" {
			t.Fatalf("custom color not applied: %+v", a.chat.AvatarLook())
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if !a.avatarPickerOpen {
			t.Fatal("color picker Escape closed the avatar picker")
		}
		click("跟随强调色")
		if a.chat.AvatarLook().Color != "" || a.accent != "#4d6bfe" {
			t.Fatal("inherit action changed accent")
		}
		previous := a.chat.AvatarLook()
		if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
			t.Fatal(err)
		}
		click("角色形状：爱心")
		if a.chat.AvatarLook() != previous || a.appearanceError == "" {
			t.Fatal("failed save changed visible avatar")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if a.avatarPickerOpen {
			t.Fatal("Escape did not dismiss picker")
		}
	}
}

func TestAvatarPickerInsideSettingsDialog(t *testing.T) {
	a := newDialogTestApp()
	a.settingsOpen, a.settingsTab = true, "appearance"
	tt := ui.NewTester(a.view, desktopRegressionWidth, desktopRegressionHeight)
	tt.Scroll(float32(desktopRegressionWidth-80), float32(desktopRegressionHeight-80), 0, 240)
	if err := tt.Click("更换角色"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("角色形状：圆团"); err != nil {
		t.Fatal(err)
	}
	if a.chat.AvatarLook().Shape != "round" {
		t.Fatal("settings picker did not update chat")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.avatarPickerOpen || !a.settingsOpen {
		t.Fatal("avatar Escape escaped the parent settings dialog")
	}
}
