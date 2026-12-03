package chat

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/theme"
)

func TestDSChromeHeaderCentersAndKeepsActions(t *testing.T) {
	for _, width := range []int{280, 420, 900} {
		for _, name := range []string{"项目讨论", strings.Repeat("长会话名称", 20)} {
			t.Run(fmt.Sprintf("%d/%d", width, len(name)), func(t *testing.T) {
				ch := New("")
				ch.sessions = []sessionMeta{{id: "one", name: name, current: true}}
				tt := ui.NewTester(ch.ViewCompact, width, 580)
				tt.Frame()
				r := auditInside(t, tt, "会话详情", float32(width), 580)
				if math.Abs(float64(r.X+r.W/2-float32(width)/2)) > 1 {
					t.Fatalf("title not centered: %+v", r)
				}
				for _, label := range []string{"打开会话目录", "changes-toggle", "会话工具"} {
					auditInside(t, tt, label, float32(width), 580)
				}
				if err := tt.Click("会话工具"); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click("效率模式"); err != nil {
					t.Fatal(err)
				}
				if !ch.efficiencyMode {
					t.Fatal("moved efficiency option did not toggle")
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				if ch.toolsOpen {
					t.Fatal("Escape did not dismiss tools")
				}
			})
		}
	}
}

func TestDSChromeHeaderTogglesShellSidebarInsteadOfOpeningDirectory(t *testing.T) {
	ch := New("")
	collapsed, toggles := false, 0
	ch.OnToggleSidebar = func() { collapsed = !collapsed; toggles++ }
	ch.SidebarToggleLabel = func() string {
		if collapsed {
			return ""
		}
		return "收起侧栏"
	}
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if _, ok := tt.Find("打开会话目录"); ok {
		t.Fatal("shell header retained a duplicate session directory action")
	}
	if err := tt.Click("收起侧栏"); err != nil {
		t.Fatal(err)
	}
	if toggles != 1 || !collapsed || ch.sessionDrawer {
		t.Fatalf("header collapse: toggles=%d collapsed=%v drawer=%v", toggles, collapsed, ch.sessionDrawer)
	}
	tt.Frame()
	if _, ok := tt.Find("展开侧栏"); ok {
		t.Fatal("chat header duplicated the visible rail’s restore action")
	}
}

func TestDSChromeComposerGrowsAndSendsMultiline(t *testing.T) {
	for _, dark := range []bool{false, true} {
		ch := New("")
		fake := newFakeClient()
		ch.client = fake
		ch.sessionID = "existing"
		tt := ui.NewTester(ch.ViewCompact, 420, 580)
		tt.SetDark(dark)
		tt.Frame()
		initial := auditInside(t, tt, "composer-card", 420, 580)
		// A new conversation reserves a larger writing area before typing.
		if initial.H < theme.WelcomeComposerHeight || initial.H > theme.WelcomeComposerHeight+2 {
			t.Fatalf("empty composer too tall: %+v", initial)
		}
		if err := tt.Click("消息输入"); err != nil {
			t.Fatal(err)
		}
		tt.Type("第一行")
		tt.Key(ui.Shift, ui.KeyEnter)
		tt.Type("第二行")
		tt.Frame()
		if ch.input != "第一行\n第二行" {
			t.Fatalf("Shift+Enter draft=%q", ch.input)
		}
		for _, line := range []string{"第三行", "第四行", "第五行"} {
			tt.Key(ui.Shift, ui.KeyEnter)
			tt.Type(line)
		}
		tt.Frame()
		grown := auditInside(t, tt, "composer-card", 420, 580)
		if grown.H <= initial.H {
			t.Fatalf("multiline did not grow: before=%+v after=%+v", initial, grown)
		}
		auditInside(t, tt, "发送", 420, 580)
		tt.Key(0, ui.KeyEnter)
		select {
		case <-fake.prompted:
		case <-time.After(time.Second):
			t.Fatal("Enter did not submit")
		}
		if fake.lastPrompt() != "第一行\n第二行\n第三行\n第四行\n第五行" || ch.input != "" {
			t.Fatalf("prompt=%q draft=%q", fake.lastPrompt(), ch.input)
		}
		tt.Frame()
		auditInside(t, tt, "停止", 420, 580)
	}
}

func TestDSChromeSessionRowSelectAndDisabled(t *testing.T) {
	ch := New("")
	ch.client = newFakeClient()
	ch.sessionID = "one"
	name := strings.Repeat("较长的会话名称", 8)
	ch.sessions = []sessionMeta{{id: "one", name: "当前会话", current: true}, {id: "two", name: name}}
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.Navigation(c) }, 264, 580)
	tt.Frame()
	r := auditInside(t, tt, "session-name-two", 264, 580)
	if r.W < theme.IconNav {
		t.Fatalf("name squeezed away: %+v", r)
	}
	if err := tt.Click("会话 " + name); err != nil {
		t.Fatal(err)
	}
	if ch.currentSessionID() != "two" || !ch.sessions[1].current {
		t.Fatal("session row did not switch")
	}
	ch.messages = []*message{{id: 1, text: "streaming"}}
	tt.Frame()
	if err := tt.Click("会话 当前会话"); err != nil {
		t.Fatal(err)
	}
	if ch.currentSessionID() != "two" {
		t.Fatal("disabled row switched during a run")
	}
}

func TestDSChromeStandaloneDirectorySharesDataNotListState(t *testing.T) {
	ch := New("")
	ch.sessions = []sessionMeta{{id: "one", name: "已有会话", current: true}}
	tt := ui.NewTester(ch.View, 1180, 780)
	tt.Frame()
	if err := tt.Click("打开会话目录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !ch.sessionDrawer {
		t.Fatal("standalone header did not open directory")
	}
	if err := tt.Click("关闭弹窗"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.sessionDrawer || len(ch.sessions) != 1 {
		t.Fatal("closing directory lost sessions")
	}
}

func TestDSChromeToolsKeyboardMovesBetweenGroups(t *testing.T) {
	ch := New("")
	ch.workbenchDir = t.TempDir()
	ch.input = "保留草稿"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	if err := tt.Click("会话工具"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyHome)
	if !tt.Focused("计划模式") {
		t.Fatal("group headings must not take keyboard focus")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeySpace)
	if !ch.efficiencyMode || !ch.toolsOpen {
		t.Fatal("keyboard preference toggle was lost or dismissed the menu")
	}
	tt.Key(0, ui.KeyEnd)
	if !tt.Focused("media-open") {
		t.Fatal("keyboard did not reach the workbench section")
	}
	tt.Key(0, ui.KeyEscape)
	if ch.toolsOpen || !tt.Focused("会话工具") || ch.input != "保留草稿" {
		t.Fatal("Escape did not restore the tools trigger with the draft intact")
	}
}

func TestDSChromeLongToolsMenuScrollsToTail(t *testing.T) {
	ch := New("")
	ch.OnToggleSplit = func() {}
	ch.OnFork = func() {}
	ch.messages = []*message{{id: 1, done: true, text: "完成的消息"}}
	ch.workbenchDir = "/tmp/" + strings.Repeat("很长的项目路径", 40) + "/session"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("会话工具"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	r := auditInside(t, tt, "会话工具列表", 420, 580)
	tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 10000)
	tt.Frame()
	auditInside(t, tt, "workbench-open", 420, 580)
	auditInside(t, tt, "media-open", 420, 580)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.toolsOpen {
		t.Fatal("Escape did not close scrolled menu")
	}
}
