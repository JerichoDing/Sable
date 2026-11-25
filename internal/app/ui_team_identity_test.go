package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

func TestTeamUIAppearanceAndModelDraftSaveCancel(t *testing.T) {
	a := teamTestApp(t)
	a.channelModels = []protocol.ModelInfo{{ID: "local/one", Name: "First", Provider: "local"}, {ID: "other/two", Name: "Second", Provider: "other"}}
	a.channelLoading, a.channelModelsError = false, ""
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	b := a.teamUI.bots[0]
	a.editTeamBot(b)
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()
	scheduleClick(t, tt, "编辑 Bot 形象")
	scheduleClick(t, tt, "角色形状：四角星")
	scheduleClick(t, tt, "角色颜色：绿色")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.teamUI.avatarOpen || a.teamUI.draft.AvatarShape != "star" || a.teamUI.draft.AvatarColor != "green" {
		t.Fatal("Escape lost draft or did not close picker")
	}
	s, _ := a.teamRuntime.Repository(context.Background())
	before, _ := s.Bot(context.Background(), b.Team, b.ID)
	if before.AvatarShape != "" {
		t.Fatal("preview saved before Save")
	}
	scheduleClick(t, tt, "选择 Bot 模型")
	scheduleClick(t, tt, "搜索 Bot 模型")
	tt.Type("other")
	tt.Frame()
	if _, ok := tt.Find("使用模型 First · local/one"); ok {
		t.Fatal("model search did not filter")
	}
	scheduleClick(t, tt, "使用模型 Second · other/two")
	if a.teamUI.modelOpen || a.teamUI.draft.Model != "other/two" {
		t.Fatal("selection failed")
	}
	scheduleClick(t, tt, "team-form-save")
	got, err := s.Bot(context.Background(), b.Team, b.ID)
	if err != nil || got.AvatarShape != "star" || got.AvatarColor != "green" || got.Model != "other/two" {
		t.Fatalf("save: %+v %v", got, err)
	}
	a.editTeamBot(got)
	a.channelModels = nil // Removed provider must not silently erase stored identity.
	tt.Frame()
	if a.teamUI.draft.Model != got.Model {
		t.Fatal("missing model erased")
	}
	scheduleClick(t, tt, "编辑 Bot 形象")
	scheduleClick(t, tt, "角色形状：爱心")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	scheduleClick(t, tt, "team-form-cancel")
	still, _ := s.Bot(context.Background(), b.Team, b.ID)
	if still.AvatarShape != "star" || still.Revision != got.Revision {
		t.Fatal("Cancel persisted draft")
	}
}

func TestTeamModelPickerProviderGroupsAndKeyboard(t *testing.T) {
	a := &App{}
	a.channelModels = []protocol.ModelInfo{{ID: "a/one", Name: "First", Provider: "a"}, {ID: "b/two", Name: "Second", Provider: "b"}}
	a.channelLoading, a.channelModelsError = false, ""
	u := &teamUIState{}
	u.draft.Model = "b/two"
	tt := foundationTester(a, 650, 700, func(c *ui.Context) { a.teamModelPickerFor(c, u) })
	tt.Frame()
	scheduleClick(t, tt, "选择 Bot 模型")
	if _, ok := tt.Find("使用模型 First · a/one"); ok {
		t.Fatal("unselected provider should start collapsed")
	}
	if _, ok := tt.Find("使用模型 Second · b/two"); !ok {
		t.Fatal("current provider should start expanded")
	}
	scheduleClick(t, tt, "模型厂商 a · a")
	if !tt.Focused("搜索 Bot 模型") {
		t.Fatal("expanding a provider stole search focus")
	}
	if _, ok := tt.Find("使用模型 First · a/one"); !ok {
		t.Fatal("provider did not expand")
	}
	scheduleClick(t, tt, "模型厂商 b · b")
	if _, ok := tt.Find("使用模型 Second · b/two"); ok {
		t.Fatal("provider did not collapse")
	}
	tt.Type("second")
	tt.Frame()
	if _, ok := tt.Find("使用模型 Second · b/two"); !ok {
		t.Fatal("search hid a match in a collapsed provider")
	}
	tt.Key(ui.Super, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if _, ok := tt.Find("使用模型 Second · b/two"); ok {
		t.Fatal("clearing search lost the manually collapsed state")
	}
	tt.Key(0, ui.KeyDown) // Default
	tt.Key(0, ui.KeyDown) // First; hidden Second must not be reachable.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if u.draft.Model != "a/one" || u.modelOpen {
		t.Fatalf("keyboard chose hidden or wrong model: %q", u.draft.Model)
	}
	scheduleClick(t, tt, "选择 Bot 模型")
	if _, ok := tt.Find("使用模型 First · a/one"); !ok {
		t.Fatal("reopened menu did not expand the new current provider")
	}
	if _, ok := tt.Find("使用模型 Second · b/two"); ok {
		t.Fatal("manual group state leaked into the next opening")
	}
}

func TestTeamModelPickerDoesNotRetargetMissingHighlight(t *testing.T) {
	a, u := &App{}, &teamUIState{}
	a.channelModels = []protocol.ModelInfo{{ID: "local/one", Name: "First", Provider: "local"}, {ID: "local/two", Name: "Second", Provider: "local"}}
	a.channelLoading, a.channelModelsError = false, ""
	u.draft.Model = "saved/model"
	tt := foundationTester(a, 650, 700, func(c *ui.Context) { a.teamModelPickerFor(c, u) })
	scheduleClick(t, tt, "选择 Bot 模型")
	tt.Type("local")
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !u.modelHighlighted || u.modelHighlight != "local/one" {
		t.Fatal("first result was not highlighted")
	}
	a.channelModels = a.channelModels[1:]
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !u.modelOpen || u.draft.Model != "saved/model" {
		t.Fatal("Enter silently selected a different model after catalog change")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if u.modelOpen || u.draft.Model != "local/two" {
		t.Fatal("explicit navigation did not select the remaining model")
	}
}

func TestTeamModelProviderGroupsFitNarrowWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, u := &App{}, &teamUIState{}
		a.channelModels = []protocol.ModelInfo{{ID: "a/one", Name: "First", Provider: "a"}, {ID: "b/two", Name: "Second", Provider: "b"}}
		a.channelLoading, a.channelModelsError = false, ""
		u.draft.Model = "a/one"
		tt := foundationTester(a, 320, 580, func(c *ui.Context) { a.teamModelPickerFor(c, u) })
		tt.SetDark(dark)
		tt.Frame()
		scheduleClick(t, tt, "选择 Bot 模型")
		foundationInside(t, foundationRect(t, tt, "Bot 模型选择器"), 320, 580)
		scheduleClick(t, tt, "模型厂商 b · b")
		if _, ok := tt.Find("使用模型 Second · b/two"); !ok || !tt.Focused("搜索 Bot 模型") {
			t.Fatalf("provider did not expand with search focus at dark=%v", dark)
		}
		tt.Key(0, ui.KeyEscape)
		if !tt.Focused("选择 Bot 模型") {
			t.Fatalf("Escape did not restore trigger focus at dark=%v", dark)
		}
	}
}

func TestTeamUIRailOpensStableIdentityAndPreservesOrdinaryChat(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.teamUI.draft.AvatarShape, a.teamUI.draft.AvatarColor = "heart", "cyan"
	a.saveTeamBot()
	b := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	ordinary := a.sessionManager.Open(a.projectRoot, "ordinary", nil)
	a.chat, a.projectChats[a.projectRoot] = ordinary, ordinary
	a.nav = "chat"
	a.frameLayout.rail = true
	tt := foundationTester(a, int(theme.SidebarRailWidth), 650, func(c *ui.Context) { a.sidebar(c) })
	tt.Frame()
	scheduleClick(t, tt, "Bot Main，尚未运行，Main")
	first := a.chat
	if !first.IsTeam() || first.AvatarLook() != (whale.Look{Shape: "heart", Color: "cyan"}) {
		t.Fatal("rail opened wrong identity or appearance")
	}
	a.showOrdinaryChat()
	if a.chat != ordinary {
		t.Fatal("ordinary session lost")
	}
	scheduleClick(t, tt, "Bot Main，尚未运行，Main")
	if a.chat != first {
		t.Fatal("rail recreated Bot session")
	}
	s, _ := a.teamRuntime.Repository(context.Background())
	bot, _ := s.Bot(context.Background(), b.Team, b.ID)
	if bot.Contexts != 1 {
		t.Fatal("rail duplicated conversation")
	}
	scheduleClick(t, tt, "团队")
	if a.nav != "team" {
		t.Fatal("rail cannot manage team")
	}
}

func TestTeamUIPickerStaysWithinWindow(t *testing.T) {
	for _, height := range []int{580, 780} {
		a := teamTestApp(t)
		a.newTeamBot(false)
		a.teamUI.draft.AvatarColor = "green"
		tt := foundationTester(a, 880, height, func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() {
				ui.Box(c).Height(float32(height) / 2).Shrink(0)
				a.teamAvatarPicker(c)
			})
		})
		tt.Frame()
		scheduleClick(t, tt, "编辑 Bot 形象")
		r, ok := tt.Find("Bot 形象选择器")
		if !ok || r.Y < 0 || r.Y+r.H > float32(height) {
			t.Fatalf("picker clipped at height %d: %+v", height, r)
		}
		tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 2000)
		tt.Frame()
		scheduleClick(t, tt, "跟随强调色")
		if a.teamUI.draft.AvatarColor != "" {
			t.Fatalf("bottom picker action unreachable at height %d", height)
		}
	}
}
