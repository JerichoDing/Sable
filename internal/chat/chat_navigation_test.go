package chat

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

func TestNavigationActionHoverReturnsToSurface(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, reduced := range []bool{false, true} {
			t.Run(fmt.Sprintf("dark=%v/reduced=%v", dark, reduced), func(t *testing.T) {
				ch := New("")
				tt := ui.NewTester(func(c *ui.Context) {
					ch.pal = theme.PaletteFor(c.Theme())
					ui.Box(c).Fill().Padding(theme.Space4).Children(func() {
						ch.navigationAction(c, "test-navigation-action", "导航操作", iconChatPlus, false)
					})
				}, 120, 120)
				tt.SetDark(dark)
				tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
				tt.Move(110, 110)
				tt.Frame()
				r := auditInside(t, tt, "导航操作", 120, 120)
				x, y := int(r.X+theme.Space2), int(r.Y+r.H/2)
				idle := tt.Image().RGBAAt(x, y)
				tt.Move(r.X+r.W/2, r.Y+r.H/2)
				tt.Frame()
				tt.Advance(theme.ColorFade * 2)
				tt.Frame()
				hover := tt.Image().RGBAAt(x, y)
				if hover == idle {
					t.Fatal("hover has no visible feedback")
				}
				tt.Move(110, 110)
				tt.Frame()
				tt.Advance(theme.ColorFade / 2)
				tt.Frame()
				mid := tt.Image().RGBAAt(x, y)
				if !reduced && (mid == idle || mid == hover) {
					t.Fatalf("hover exit did not fade: idle=%v hover=%v mid=%v", idle, hover, mid)
				}
				if reduced && mid != idle {
					t.Fatalf("reduced motion did not return immediately: idle=%v mid=%v", idle, mid)
				}
				tt.Advance(theme.ColorFade * 2)
				tt.Frame()
				if end := tt.Image().RGBAAt(x, y); end != idle {
					t.Fatalf("hover exit ended on the wrong surface: idle=%v end=%v", idle, end)
				}
			})
		}
	}
}

func TestDSNavigationSearchAndKeyboard(t *testing.T) {
	ch := New("")
	ch.client = newFakeClient()
	ch.sessionID = "one"
	ch.input = "保留草稿"
	ch.sessions = []sessionMeta{{id: "one", name: "当前会话", current: true}, {id: "two", name: "接口设计", firstMessage: "Go API"}}
	navigated := false
	ch.OnNavigate = func() { navigated = true }
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).Children(func() { ch.NavigationActions(c) })
			ui.Box(c).Grow(1).FillWidth().Children(func() { ch.Navigation(c) })
		})
	}, 600, 580)
	tt.Frame()
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatal(err)
	}
	tt.Type(" aPi ")
	tt.Frame()
	if got := matchingSessions(ch.sessions, ch.navigationQuery); len(got) != 1 || got[0].id != "two" {
		t.Fatalf("matches=%+v", got)
	}
	if ch.input != "保留草稿" || ch.currentSessionID() != "one" {
		t.Fatal("search mutated draft or selection")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ch.currentSessionID() != "two" || ch.navigationSearchOpen || !navigated {
		t.Fatal("keyboard search selection failed")
	}
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatal(err)
	}
	tt.Type("没有这个会话")
	tt.Frame()
	if len(matchingSessions(ch.sessions, ch.navigationQuery)) != 0 {
		t.Fatal("query retained stale results")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.navigationSearchOpen {
		t.Fatal("Escape left search open")
	}
}

func TestDSNavigationRailScrollAndDisabled(t *testing.T) {
	for _, dark := range []bool{false, true} {
		ch := New("")
		ch.client = newFakeClient()
		ch.sessionID = "0"
		for i := 0; i < 30; i++ {
			ch.sessions = append(ch.sessions, sessionMeta{id: fmt.Sprint(i), name: fmt.Sprintf("会话 %d", i), current: i == 0})
		}
		tt := ui.NewTester(func(c *ui.Context) { ch.NavigationRail(c) }, 88, 300)
		tt.SetDark(dark)
		tt.Frame()
		r := auditInside(t, tt, "会话 会话 0", 88, 300)
		if r.W != theme.SidebarRailSessionWidth || r.H != theme.SidebarRailRow || r.X+r.W/2 != 44 {
			t.Fatalf("rail row=%+v", r)
		}
		tt.Scroll(44, 150, 0, 10000)
		tt.Frame()
		auditInside(t, tt, "会话 会话 29", 88, 300)
		if err := tt.Click("会话 会话 29"); err != nil {
			t.Fatal(err)
		}
		if ch.currentSessionID() != "29" {
			t.Fatal("rail selection failed")
		}
		ch.messages = []*message{{id: 1, text: "running"}}
		tt.Frame()
		if err := tt.Click("会话 会话 28"); err != nil {
			t.Fatal(err)
		}
		if ch.currentSessionID() != "29" {
			t.Fatal("disabled rail switched session")
		}
	}
}

func TestDSNavigationRowWidthAndContextMenu(t *testing.T) {
	for _, dark := range []bool{false, true} {
		ch := New("")
		ch.client = newFakeClient()
		ch.sessionID = "one"
		name := strings.Repeat("长会话名", 20)
		ch.sessions = []sessionMeta{{id: "one", name: name, current: true, firstMessage: "保留真实消息预览，超过可用宽度时省略"}, {id: "two", name: "代码审查", firstMessage: "检查侧栏的布局和交互"}}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Padding(theme.Space3).Background(theme.PaletteFor(c.Theme()).Sidebar).Children(func() { ch.Navigation(c) })
		}, 264, 300)
		tt.SetDark(dark)
		tt.Frame()
		r := auditInside(t, tt, "session-name-one", 264, 300)
		if r.W < 170 {
			t.Fatalf("permanent actions squeezed title: %+v", r)
		}
		tt.Key(0, ui.KeyTab)
		tt.Key(ui.Shift, ui.KeyF10)
		if menu := tt.Menu(); len(menu) != 1 || menu[0] != "删除会话" {
			t.Fatalf("keyboard context menu=%v", menu)
		}
		tt.CloseMenu()
		tt.Move(263, 299)
		tt.Frame()
		if ch.currentSessionID() != "one" {
			t.Fatal("opening context menu switched session")
		}
		if dir := os.Getenv("SIDEBAR_SNAPSHOT_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("sidebar-list-%v.png", dark)))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
}

func TestNavigationAvatarTracksBackgroundState(t *testing.T) {
	for _, tc := range []struct {
		name string
		meta sessionMeta
		want whale.State
	}{
		{"idle", sessionMeta{}, whale.Idle},
		{"running", sessionMeta{running: true}, whale.Working},
		{"needs attention", sessionMeta{running: true, waiting: true}, whale.Alert},
		{"unread failure", sessionMeta{unread: true, outcome: "failed"}, whale.Alert},
		{"acknowledged failure", sessionMeta{outcome: "failed"}, whale.Idle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sessionAvatarState(tc.meta); got != tc.want {
				t.Fatalf("state = %q, want %q", got, tc.want)
			}
		})
	}
	for _, reduced := range []bool{false, true} {
		t.Run(map[bool]string{false: "animated", true: "reduced"}[reduced], func(t *testing.T) {
			ch := New("")
			tt := ui.NewTester(func(c *ui.Context) {
				ch.pal = theme.PaletteFor(c.Theme())
				ch.navigationSessionRow(c, sessionMeta{id: "running", name: "运行中", running: true}, false)
			}, 320, 100)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			before := append([]byte(nil), tt.Image().Pix...)
			tt.Advance(theme.MotionBase)
			tt.Frame()
			changed := !bytes.Equal(before, tt.Image().Pix)
			if changed == reduced {
				t.Fatalf("visual change = %v with reduced motion = %v", changed, reduced)
			}
		})
	}
}

func TestNavigationAvatarUsesMatchingLiveSessionPhase(t *testing.T) {
	viewer, target := New(""), New("")
	viewer.projectRoot, target.projectRoot = "/project", "/project"
	viewer.manager = &Manager{views: map[string]*Chat{"target": target}}
	target.messages = []*message{{tools: []*toolCall{{name: "read_file", state: toolRunning}}}}
	row := sessionMeta{id: "target", projectRoot: "/project", running: true}
	if got := viewer.navigationAvatarState(row); got != whale.Searching {
		t.Fatalf("read phase = %v", got)
	}
	target.messages[0].tools[0].name = "message_bot"
	if got := viewer.navigationAvatarState(row); got != whale.Sending {
		t.Fatalf("collaboration phase = %v", got)
	}
	target.question = &pendingQuestion{}
	if got := viewer.navigationAvatarState(row); got != whale.Alert {
		t.Fatalf("question did not override live phase: %v", got)
	}
	row.projectRoot = "/other-project"
	if got := viewer.navigationAvatarState(row); got != whale.Working {
		t.Fatalf("activity leaked across projects: %v", got)
	}
}

func TestBackgroundBotKeepsIdentityAndOpensItsLiveSession(t *testing.T) {
	viewer, target := New(""), New("")
	viewer.projectRoot, target.projectRoot = "/project", "/project"
	target.sessionID = "group-session"
	target.team = &teamConversation{binding: team.Context{Team: "team", Bot: "worker", ID: "group-context", Kind: "group", GroupName: "项目讨论"}}
	target.SetAvatarLook(whale.Look{Shape: "star", Color: "cyan"})
	target.runActive = true
	target.messages = []*message{{tools: []*toolCall{{name: "read_file", state: toolRunning}}}}
	var selected *Chat
	m := &Manager{views: map[string]*Chat{target.sessionID: target}, dispatch: func(fn func()) { fn() }, OnSelect: func(_, next *Chat) { selected = next }}
	viewer.manager, target.manager = m, m
	viewer.AvatarLookup = func(string, string) whale.Look { return whale.Look{Shape: "whale", Color: "blue"} }
	rows := m.backgroundRows()
	if len(rows) != 1 || !rows[0].teamSession || rows[0].firstMessage != "群聊 · 项目讨论" {
		t.Fatalf("background Bot lost its identity: %+v", rows)
	}
	if got := viewer.sessionAvatarLook(rows[0]); got != target.AvatarLook() {
		t.Fatalf("background Bot used ordinary avatar: %+v", got)
	}
	if got := viewer.navigationAvatarState(rows[0]); got != whale.Searching {
		t.Fatalf("background Bot lost live tool state: %v", got)
	}
	if got := viewer.navigationAvatarID(rows[0]); got != "team\x00worker" {
		t.Fatalf("background Bot motion identity = %q", got)
	}
	viewer.openNavigationSession(rows[0])
	if selected != target {
		t.Fatal("background entry opened a different session")
	}
	delete(m.views, target.sessionID)
	selected = nil
	viewer.backgroundOpen = true
	viewer.openNavigationSession(rows[0])
	if selected != nil || m.views[target.sessionID] != nil || viewer.backgroundOpen || viewer.connErr == "" {
		t.Fatal("stale background entry recreated a Bot context as ordinary history")
	}
}

func TestBackgroundBotShowsUnresolvedRun(t *testing.T) {
	viewer, target := New(""), New("")
	viewer.projectRoot, target.projectRoot = "/project", "/project"
	target.sessionID = "group-session"
	target.team = &teamConversation{
		binding: team.Context{Team: "team", Bot: "worker", ID: "group-context", Kind: "group", GroupName: "项目讨论"},
		run:     team.Run{ID: "run", State: "interrupted"},
	}
	var selected *Chat
	m := &Manager{views: map[string]*Chat{target.sessionID: target}, OnSelect: func(_, next *Chat) { selected = next }}
	viewer.manager, target.manager = m, m
	rows := m.backgroundRows()
	if len(rows) != 1 || !rows[0].unresolved || viewer.navigationAvatarState(rows[0]) != whale.Waiting {
		t.Fatalf("unresolved Bot absent from background activity: %+v", rows)
	}
	tt := ui.NewTester(func(c *ui.Context) {
		viewer.pal = theme.PaletteFor(c.Theme())
		viewer.navigationSessionRow(c, rows[0], false)
	}, 500, 100)
	tt.Frame()
	if !tt.HasText("结果待确认 · 群聊 · 项目讨论") {
		t.Fatal("unresolved status or originating group was not shown")
	}
	if err := tt.Click("会话 " + sessionTitle(rows[0])); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if selected != target {
		t.Fatal("unresolved background row opened a different session")
	}
	target.question = &pendingQuestion{}
	if got := viewer.navigationAvatarState(m.backgroundRows()[0]); got != whale.Alert {
		t.Fatalf("pending question did not take precedence: %v", got)
	}
	target.question = nil
	target.team.run.State = "succeeded"
	if len(m.backgroundRows()) != 0 {
		t.Fatal("resolved run remained in the background list")
	}
}

func TestNavigationHistoryUsesCurrentSessionStatus(t *testing.T) {
	viewer, target := New(""), New("")
	viewer.projectRoot, target.projectRoot = "/project", "/project"
	viewer.manager = &Manager{views: map[string]*Chat{"target": target}}
	row := sessionMeta{id: "target", projectRoot: "/project", historyResult: true}
	target.runActive = true
	target.question = &pendingQuestion{}
	got := viewer.navigationSessionMeta(row)
	if !got.running || !got.waiting {
		t.Fatal("history snapshot did not show the live run and question")
	}
	target.runActive, target.question, target.unread, target.lastOutcome = false, nil, true, "failed"
	got = viewer.navigationSessionMeta(row)
	if got.running || got.waiting || !got.unread || got.outcome != "failed" {
		t.Fatal("history snapshot retained stale run status")
	}
	row.projectRoot = "/other-project"
	got = viewer.navigationSessionMeta(row)
	if got.running || got.waiting || got.unread {
		t.Fatal("history status leaked across projects")
	}
}

func TestNavigationHistoryRefreshesVisibleStatus(t *testing.T) {
	viewer, target := New(""), New("")
	viewer.projectRoot, target.projectRoot = "/project", "/project"
	viewer.manager = &Manager{views: map[string]*Chat{"target": target}}
	target.runActive, target.question = true, &pendingQuestion{}
	row := sessionMeta{id: "target", name: "历史会话", firstMessage: "示例", projectRoot: "/project", historyResult: true}
	tt := ui.NewTester(func(c *ui.Context) {
		viewer.pal = theme.PaletteFor(c.Theme())
		viewer.navigationSessionRow(c, row, false)
	}, 500, 100)
	tt.Frame()
	if !tt.HasText("等待你的处理 · project · 示例") {
		t.Fatal("waiting state was not shown in the history row")
	}
	target.runActive, target.question, target.unread, target.lastOutcome = false, nil, true, "failed"
	tt.Frame()
	if !tt.HasText("执行失败 · project · 示例") || tt.HasText("等待你的处理 · project · 示例") {
		t.Fatal("history row did not refresh after the run ended")
	}
}

func TestNavigationAvatarHoverRespondsWithinRow(t *testing.T) {
	frames := make([][]byte, 2)
	for i, reduced := range []bool{false, true} {
		ch := New("")
		tt := ui.NewTester(func(c *ui.Context) {
			ch.pal = theme.PaletteFor(c.Theme())
			ch.navigationSessionRow(c, sessionMeta{id: "idle", name: "会话"}, false)
		}, 320, 100)
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Frame()
		r, ok := tt.Find("会话 会话")
		if !ok {
			t.Fatal("missing row")
		}
		tt.Move(r.X+theme.Space2+theme.SessionAvatarSize/2, r.Y+r.H/2)
		tt.Advance(theme.MotionSlow)
		tt.Frame()
		frames[i] = append([]byte(nil), tt.Image().Pix...)
	}
	if bytes.Equal(frames[0], frames[1]) {
		t.Fatal("hovering the avatar did not produce pet feedback")
	}
}

func TestBusyNavigationKeepsActivityMotionAndDisablesSelection(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		ch := New("")
		ch.messages = []*message{{id: 1}}
		navigated := false
		ch.OnNavigate = func() { navigated = true }
		tt := ui.NewTester(func(c *ui.Context) {
			ch.pal = theme.PaletteFor(c.Theme())
			ch.navigationSessionRow(c, sessionMeta{id: "running", name: "运行中的会话", running: true}, false)
		}, 320, 100)
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Move(310, 90)
		tt.Frame()
		before := append([]byte(nil), tt.Image().Pix...)
		tt.Advance(theme.WhaleBob.Duration / 3)
		tt.Frame()
		if changed := !bytes.Equal(before, tt.Image().Pix); changed == reduced {
			t.Fatalf("reduced=%v: activity changed=%v", reduced, changed)
		}
		if err := tt.Click("会话 运行中的会话"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if navigated {
			t.Fatal("busy session row allowed navigation")
		}
	}
}

func TestNavigationSearchBotAvatarFollowsRunState(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		for _, disabled := range []bool{false, true} {
			ch := New("")
			ch.navigationSearchOpen = true
			look := whale.Look{Shape: "star"}
			ch.NavigationSearchItems = func(string) []NavigationSearchItem {
				return []NavigationSearchItem{{ID: "bot", Title: "工作中", Section: "Bot", Look: &look, State: whale.Working, Disabled: disabled, Run: func() {}}}
			}
			tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			tt.Advance(theme.MotionSlow * 2)
			tt.Frame()
			r, ok := tt.Find("搜索结果 工作中")
			if !ok {
				t.Fatal("search Bot missing")
			}
			crop := image.Rect(int(r.X+theme.Space2), int(r.Y+(r.H-theme.SessionAvatarSize)/2), int(r.X+theme.Space2+theme.SessionAvatarSize), int(r.Y+(r.H+theme.SessionAvatarSize)/2))
			frame := func() []byte {
				var b bytes.Buffer
				if err := png.Encode(&b, tt.Image().SubImage(crop)); err != nil {
					t.Fatal(err)
				}
				return b.Bytes()
			}
			before := frame()
			tt.Advance(theme.MotionBase)
			tt.Frame()
			if changed := !bytes.Equal(before, frame()); changed == reduced {
				t.Fatalf("search Bot avatar changed = %v, reduced = %v, disabled = %v", changed, reduced, disabled)
			}
		}
	}
}

func TestDisabledSearchBotDoesNotReactToHover(t *testing.T) {
	ch := New("")
	ch.navigationSearchOpen = true
	look := whale.Look{Shape: "star"}
	chosen := false
	ch.NavigationSearchItems = func(string) []NavigationSearchItem {
		return []NavigationSearchItem{{ID: "bot", Title: "忙碌的 Bot", Section: "Bot", Look: &look, Disabled: true, Run: func() { chosen = true }}}
	}
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
	tt.Move(790, 690)
	tt.Frame()
	tt.Advance(theme.MotionSlow * 2)
	r, ok := tt.Find("搜索结果 忙碌的 Bot")
	if !ok {
		t.Fatal("disabled Bot missing")
	}
	crop := image.Rect(int(r.X+theme.Space2), int(r.Y+(r.H-theme.SessionAvatarSize)/2), int(r.X+theme.Space2+theme.SessionAvatarSize), int(r.Y+(r.H+theme.SessionAvatarSize)/2))
	frame := func() []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, tt.Image().SubImage(crop)); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	before := frame()
	tt.Move(float32(crop.Min.X+crop.Max.X)/2, float32(crop.Min.Y+crop.Max.Y)/2)
	tt.Advance(theme.MotionSlow * 2)
	tt.Frame()
	if !bytes.Equal(before, frame()) {
		t.Fatal("disabled Bot reacted to hover")
	}
	if err := tt.Click("搜索结果 忙碌的 Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if chosen {
		t.Fatal("disabled Bot was selected")
	}
}

func TestNavigationSearchKeyboardWithoutManager(t *testing.T) {
	ch := New("")
	ch.client = newFakeClient()
	ch.sessionID, ch.input = "one", "保留草稿"
	ch.sessions = []sessionMeta{{id: "one", name: "第一条", current: true}, {id: "two", name: "第二条"}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ch.NavigationActions(c)
			ch.Navigation(c)
		})
	}, 600, 580)
	tt.Frame()
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if ch.historySearch.cursor != 1 || !tt.Focused("会话搜索词") {
		t.Fatal("arrow did not highlight second result while retaining input focus")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ch.currentSessionID() != "two" || ch.navigationSearchOpen {
		t.Fatal("Enter did not open highlighted result")
	}
}

func TestNavigationSearchKeepsSelectionAsHistoryArrives(t *testing.T) {
	h, _ := historyFixture(t)
	ch := New("")
	ch.manager, ch.projectRoot, ch.navigationSearchOpen = h.manager, t.TempDir(), true
	ch.historySearch.loading = true
	picked := ""
	ch.NavigationSearchItems = func(string) []NavigationSearchItem {
		return []NavigationSearchItem{{ID: "settings", Title: "打开设置", Section: "操作", Run: func() { picked = "settings" }}}
	}
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
	tt.Frame()
	if _, ok := tt.Find("搜索结果 打开设置"); !ok {
		t.Fatal("local command unavailable while history loads")
	}
	ch.historySearch.rows = []sessionMeta{{id: "history", name: "历史", projectRoot: ch.projectRoot}}
	ch.historySearch.loading = false
	tt.Frame()
	if ch.historySearch.cursor != 1 {
		t.Fatalf("history insertion retargeted selected command: %d", ch.historySearch.cursor)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if picked != "settings" || ch.navigationSearchOpen {
		t.Fatal("Enter did not open retained command")
	}
}

func TestNavigationSearchDoesNotRetargetRemovedAction(t *testing.T) {
	ch := New("")
	ch.navigationSearchOpen = true
	available := true
	picked := ""
	ch.NavigationSearchItems = func(string) []NavigationSearchItem {
		var out []NavigationSearchItem
		if available {
			out = append(out, NavigationSearchItem{ID: "bot", Title: "Bot", Run: func() { picked = "bot" }})
		}
		return append(out, NavigationSearchItem{ID: "settings", Title: "设置", Run: func() { picked = "settings" }})
	}
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
	tt.Frame()
	available = false
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if picked != "" || !ch.navigationSearchOpen {
		t.Fatal("Enter retargeted a removed result")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if picked != "settings" {
		t.Fatal("keyboard could not select an available result")
	}
}

func TestNavigationSearchRetainsTemporarilyDisabledResult(t *testing.T) {
	ch := New("")
	ch.navigationSearchOpen = true
	busy, picked := false, ""
	ch.NavigationSearchItems = func(string) []NavigationSearchItem {
		return []NavigationSearchItem{
			{ID: "bot", Title: "Bot", Disabled: busy, Run: func() { picked = "bot" }},
			{ID: "settings", Title: "设置", Run: func() { picked = "settings" }},
		}
	}
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
	tt.Frame()
	busy = true
	tt.Frame()
	if _, ok := tt.Find("搜索结果 Bot"); !ok || ch.historySearch.cursorKey != "action:bot" {
		t.Fatal("busy state removed or retargeted the selected Bot")
	}
	if err := tt.Click("搜索结果 Bot"); err != nil {
		t.Fatal(err)
	}
	if picked != "" || !ch.navigationSearchOpen || !tt.Focused("会话搜索词") {
		t.Fatal("click activated a disabled result")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if picked != "" || !ch.navigationSearchOpen {
		t.Fatal("Enter activated a disabled result")
	}
	busy = false
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if picked != "bot" || ch.navigationSearchOpen {
		t.Fatal("restored result did not retain its selection")
	}
}

func TestNavigationSearchSkipsDisabledAndRechecksPendingChoice(t *testing.T) {
	ch := New("")
	ch.navigationSearchOpen = true
	busy, picked := true, ""
	ch.NavigationSearchItems = func(string) []NavigationSearchItem {
		return []NavigationSearchItem{
			{ID: "first", Title: "第一项", Run: func() { picked = "first" }},
			{ID: "busy", Title: "处理中", Disabled: busy, Run: func() { picked = "busy" }},
			{ID: "last", Title: "最后一项", Run: func() { picked = "last" }},
		}
	}
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	if ch.historySearch.cursorKey != "action:last" {
		t.Fatal("keyboard did not skip the disabled result")
	}
	busy = false
	rows := ch.navigationSearchResults("")
	choice := rows[1]
	ch.historySearch.chosen = &choice
	busy = true
	tt.Frame()
	if !ch.navigationSearchOpen || picked != "" {
		t.Fatal("stale pending choice activated after becoming disabled")
	}
}

func TestNavigationSearchHoverAndKeyboardShareHighlight(t *testing.T) {
	ch := New("")
	ch.navigationSearchOpen = true
	picked := ""
	ch.NavigationSearchItems = func(string) []NavigationSearchItem {
		return []NavigationSearchItem{
			{ID: "one", Title: "第一项", Run: func() { picked = "one" }},
			{ID: "two", Title: "第二项", Run: func() { picked = "two" }},
		}
	}
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
	tt.Frame()
	r, ok := tt.Find("搜索结果 第二项")
	if !ok {
		t.Fatal("missing second result")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if ch.historySearch.cursor != 1 {
		t.Fatal("pointer movement did not highlight its result")
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if ch.historySearch.cursor != 0 {
		t.Fatal("stationary pointer overrode keyboard navigation")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if picked != "one" {
		t.Fatalf("selected %q, want keyboard selection", picked)
	}
}

func TestNavigationSearchRevealsSessionStatus(t *testing.T) {
	h, _ := historyFixture(t)
	root := t.TempDir()
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	ch.navigationSearchOpen = true
	ch.navigationQuery = "历史"
	ch.historySearch.query = "历史"
	ch.historySearch.rows = []sessionMeta{{id: "other", projectRoot: root, name: "历史", archived: true}}
	called, archived, pinned := false, false, false
	ch.OnNavigationSessionReveal = func(a, p bool) { called, archived, pinned = true, a, p }
	rows := ch.navigationSearchResults("历史")
	if len(rows) != 1 {
		t.Fatalf("unexpected results: %+v", rows)
	}
	ch.chooseNavigationSearchResult(rows[0])
	if !called || !archived || pinned || ch.navigationSearchOpen {
		t.Fatal("history search did not reveal the chosen archived session")
	}
}

func TestNavigationSearchClearRestoresResultsAndFocus(t *testing.T) {
	ch := New("")
	ch.client = newFakeClient()
	ch.sessionID, ch.input = "one", "保留草稿"
	ch.sessions = []sessionMeta{{id: "one", name: "第一条", current: true}, {id: "two", name: "第二条"}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { ch.NavigationActions(c); ch.Navigation(c) })
	}, 600, 580)
	tt.Frame()
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatal(err)
	}
	tt.Type("第二")
	tt.Frame()
	if rows := ch.navigationSearchResults(ch.navigationQuery); len(rows) != 1 || rows[0].session.id != "two" {
		t.Fatal("search did not filter")
	}
	if err := tt.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.navigationQuery != "" || !tt.Focused("会话搜索词") {
		t.Fatal("clear did not restore empty input focus")
	}
	if rows := ch.navigationSearchResults(ch.navigationQuery); len(rows) != 2 {
		t.Fatal("clear did not restore results")
	}
	if _, ok := tt.Find("清除搜索"); ok {
		t.Fatal("clear button remained after input was emptied")
	}
	tt.Type("第一")
	tt.Frame()
	if ch.navigationQuery != "第一" || ch.input != "保留草稿" {
		t.Fatal("typing after clear changed the wrong draft")
	}
}

func TestNavigationSearchClearIsKeyboardReachable(t *testing.T) {
	ch := New("")
	ch.navigationSearchOpen = true
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 600, 500)
	tt.Frame()
	tt.Type("query")
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("清除搜索") {
		t.Fatal("clear button is not reachable by keyboard")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ch.navigationQuery != "" || !tt.Focused("会话搜索词") {
		t.Fatal("keyboard clear did not return focus to input")
	}
}

func TestNavigationSearchEmptyKeepsPanelSize(t *testing.T) {
	for _, dark := range []bool{false, true} {
		ch := New("")
		ch.navigationSearchOpen = true
		ch.NavigationSearchItems = func(q string) []NavigationSearchItem {
			if q != "" {
				return nil
			}
			return []NavigationSearchItem{{ID: "one", Title: "一个结果", Run: func() {}}}
		}
		tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 880, 580)
		tt.SetDark(dark)
		tt.Advance(2 * theme.MotionSlow)
		tt.Frame()
		before, ok := tt.Find("搜索面板")
		if !ok {
			t.Fatal("missing search dialog")
		}
		tt.Type("no match")
		tt.Frame()
		after, ok := tt.Find("搜索面板")
		if !ok || before.H != after.H || before.Y != after.Y {
			t.Fatalf("dialog jumped on empty result: %+v -> %+v", before, after)
		}
		if _, ok := tt.Find("没有匹配的结果"); !ok {
			t.Fatal("missing empty state")
		}
	}
}
