package app

import (
	"bytes"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/services/settings"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

func TestBusyRosterKeepsRunningAvatarAndDisablesAction(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a := &App{}
		a.teamUI.busy = true
		a.teamUI.bots = []team.Bot{{Team: "team", ID: "bot", Name: "Test Bot", RunState: "running"}}
		a.nav = "team"
		tt := foundationTester(a, 320, 200, a.teamSidebar)
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Move(310, 190)
		tt.Frame()
		before := append([]byte(nil), tt.Image().Pix...)
		tt.Advance(theme.WhaleBob.Duration / 3)
		tt.Frame()
		changed := !bytes.Equal(before, tt.Image().Pix)
		if changed == reduced {
			t.Fatalf("running avatar changed=%v with reduced motion=%v", changed, reduced)
		}
		if err := tt.Click("Bot Test Bot"); err != nil {
			t.Fatal(err)
		}
		if a.nav != "team" || a.chat != nil {
			t.Fatal("busy roster allowed navigation")
		}
	}
}

func TestBusyRosterDisablesAvatarHover(t *testing.T) {
	a := &App{}
	a.teamUI.busy = true
	a.teamUI.bots = []team.Bot{{Team: "team", ID: "bot", Name: "Test Bot"}}
	tt := foundationTester(a, 320, 200, a.teamSidebar)
	tt.Move(310, 190)
	tt.Frame()
	tt.Advance(theme.MotionSlow * 2)
	r := foundationRect(t, tt, "Bot Test Bot")
	x, y := int(r.X+theme.Space2), int(r.Y+(r.H-theme.SidebarBotAvatar)/2)
	avatar := image.Rect(x, y, x+int(theme.SidebarBotAvatar), y+int(theme.SidebarBotAvatar)).Intersect(tt.Image().Bounds())
	if avatar.Empty() {
		t.Fatal("roster avatar outside window")
	}
	// A disabled row may show its tooltip outside the avatar.
	pixels := func() []byte {
		crop := image.NewRGBA(avatar)
		draw.Draw(crop, avatar, tt.Image(), avatar.Min, draw.Src)
		return crop.Pix
	}
	before := pixels()
	tt.Move(float32(x)+theme.SidebarBotAvatar/2, float32(y)+theme.SidebarBotAvatar/2)
	tt.Advance(theme.MotionSlow * 2)
	tt.Frame()
	if !bytes.Equal(before, pixels()) {
		t.Fatal("disabled roster avatar reacted to hover")
	}
}

func TestBotFormAvatarFollowsRunAndReducedMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a := &App{}
		a.teamUI.mode = "edit"
		a.teamUI.draft = team.Bot{Team: "team", ID: "bot", Name: "Bot", RunState: "running"}
		tt := foundationTester(a, 320, 100, func(c *ui.Context) { a.teamAvatarPickerFor(c, &a.teamUI) })
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Move(310, 90)
		tt.Frame()
		before := append([]byte(nil), tt.Image().Pix...)
		tt.Advance(theme.WhaleBob.Duration / 3)
		tt.Frame()
		if changed := !bytes.Equal(before, tt.Image().Pix); changed == reduced {
			t.Fatalf("form avatar changed=%v with reduced motion=%v", changed, reduced)
		}
	}
}

func TestBusyBotFormKeepsActivityMotionButDisablesPicker(t *testing.T) {
	for _, identity := range []bool{false, true} {
		for _, reduced := range []bool{false, true} {
			a := &App{}
			u := &a.teamUI
			u.busy = true
			u.draft = team.Bot{Team: "team", ID: "bot", Name: "Bot"}
			tt := foundationTester(a, 320, 150, func(c *ui.Context) {
				a.teamAvatarPickerPresentation(c, u, identity, whale.Working)
			})
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Move(310, 140)
			tt.Frame()
			before := append([]byte(nil), tt.Image().Pix...)
			tt.Advance(theme.WhaleBob.Duration / 3)
			tt.Frame()
			if changed := !bytes.Equal(before, tt.Image().Pix); changed == reduced {
				t.Fatalf("identity=%v reduced=%v: avatar changed=%v", identity, reduced, changed)
			}
			if err := tt.Click("编辑 Bot 形象"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if u.avatarOpen {
				t.Fatal("busy form allowed editing the avatar")
			}
		}
	}
}

func TestBotTaskAndCapabilityPagesShowLiveIdentity(t *testing.T) {
	for _, capability := range []bool{false, true} {
		for _, reduced := range []bool{false, true} {
			a := groupTestApp(t)
			bot := a.teamUI.bots[0]
			if capability {
				a.openBotCapabilities(bot, false)
			} else {
				a.openBotAutomations(bot)
			}
			for i := range a.teamUI.bots {
				if a.teamUI.bots[i].ID == bot.ID {
					a.teamUI.bots[i].RunState = "running"
				}
			}
			a.teamUI.busy = true
			tt := foundationTester(a, 800, 600, a.teamView)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Move(790, 590)
			tt.Frame()
			if _, ok := tt.Find("Bot 状态：" + bot.Name + "，运行中"); !ok {
				t.Fatal("page did not expose the owning Bot's status")
			}
			before := append([]byte(nil), tt.Image().Pix...)
			tt.Advance(theme.WhaleBob.Duration / 3)
			tt.Frame()
			if changed := !bytes.Equal(before, tt.Image().Pix); changed == reduced {
				t.Fatalf("capability=%v reduced=%v: avatar changed=%v", capability, reduced, changed)
			}
		}
	}
}

func TestBotFormStatusRefreshKeepsDraftAndCopyIdle(t *testing.T) {
	a := &App{}
	u := &a.teamUI
	u.loaded, u.mode = true, "edit"
	u.draft = team.Bot{Team: "team", ID: "bot", Name: "Unsaved name", RunState: "running"}
	u.bots = []team.Bot{{Team: "other", ID: "bot", RunState: "running"}, {Team: "team", ID: "bot", RunState: "interrupted"}}
	if state := a.teamDraftAvatarState(u); state != whale.Waiting {
		t.Fatalf("updated context not reflected: %v", state)
	}
	if u.draft.Name != "Unsaved name" || u.draft.RunState != "running" {
		t.Fatal("status refresh overwrote the form draft")
	}
	u.mode = "create"
	if state := a.teamDraftAvatarState(u); state != whale.Idle {
		t.Fatalf("new copy inherited source status: %v", state)
	}
}

func TestBotMotionPreferencePersistsAndReachesChats(t *testing.T) {
	a := modelTestApp(t)
	path := filepath.Join(t.TempDir(), "settings.json")
	a.settingsStore = settings.NewStore(path)
	if err := a.settingsStore.Save(settings.Settings{DefaultModel: "provider/model"}); err != nil {
		t.Fatal(err)
	}
	a.chats[1] = a.newChat()
	tt := foundationTester(a, 500, 140, func(c *ui.Context) { a.botMotionRow(c) })
	tt.Frame()
	scheduleClick(t, tt, "活泼")
	stored, err := a.settingsStore.Load()
	if err != nil || stored.BotMotion != "lively" || stored.DefaultModel != "provider/model" {
		t.Fatalf("preference not persisted safely: %+v %v", stored, err)
	}
	for _, ch := range []*chat.Chat{a.chat, a.chats[1], a.newChat()} {
		if ch.CharacterMotion() != whale.Lively {
			t.Fatal("motion setting did not reach an existing or new chat")
		}
	}
	scheduleClick(t, tt, "安静")
	if a.botMotion != whale.Quiet || a.chat.CharacterMotion() != whale.Quiet {
		t.Fatal("quiet setting did not apply")
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	scheduleClick(t, tt, "标准")
	if a.botMotion != whale.Quiet || a.chat.CharacterMotion() != whale.Quiet || a.appearanceError == "" {
		t.Fatal("failed save changed the live preference")
	}
}

func TestBotMotionPreferenceDrivesLiveAvatarAndRespectsSystem(t *testing.T) {
	a := modelTestApp(t)
	tt := foundationTester(a, 500, 220, func(c *ui.Context) {
		ui.Column(c).Children(func() {
			a.botMotionRow(c)
			whale.View(c.Key("live-bot"), whale.Options{Size: theme.DetailAvatarSize, Motion: a.botMotion, Live: true, ID: "test-bot"})
		})
	})
	tt.Frame()
	scheduleClick(t, tt, "活泼")
	tt.Move(490, 210)
	tt.Advance(theme.MotionSlow * 2)
	before := append([]byte(nil), tt.Image().Pix...)
	changed := false
	for i := 0; i < 18; i++ {
		tt.Advance(time.Second / 2)
		changed = changed || !bytes.Equal(before, tt.Image().Pix)
	}
	if !changed {
		t.Fatal("lively avatar did not show idle motion")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Advance(theme.MotionSlow * 2)
	still := append([]byte(nil), tt.Image().Pix...)
	tt.Advance(2 * time.Second)
	if !bytes.Equal(still, tt.Image().Pix) {
		t.Fatal("system reduced motion did not freeze the avatar")
	}
	tt.SetPreferences(ui.Preferences{})
	tt.Frame()
	scheduleClick(t, tt, "安静")
	tt.Move(490, 210)
	tt.Advance(theme.MotionSlow * 2)
	still = append([]byte(nil), tt.Image().Pix...)
	tt.Advance(2 * time.Second)
	if !bytes.Equal(still, tt.Image().Pix) {
		t.Fatal("quiet idle avatar did not stay still")
	}
}

func TestBotMotionPreferenceFitsNarrowSettings(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := modelTestApp(t)
		tt := foundationTester(a, 320, 300, func(c *ui.Context) {
			a.settingsListSection(c, "角色", func() { a.botMotionRow(c) })
		})
		tt.SetDark(dark)
		tt.Frame()
		for _, label := range []string{"安静", "标准", "活泼"} {
			foundationInside(t, foundationRect(t, tt, label), 320, 300)
		}
		scheduleClick(t, tt, "活泼")
		if a.botMotion != whale.Lively {
			t.Fatalf("narrow setting failed in dark=%v", dark)
		}
	}
}
