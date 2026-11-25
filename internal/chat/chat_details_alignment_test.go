package chat

import (
	"fmt"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

func TestDetailModelMenuOwnsOnePopup(t *testing.T) {
	ch := selectorFixture()
	ch.rightPanel = panelDetails
	ch.input = "keep draft"
	tt := ui.NewTester(func(c *ui.Context) { ch.ViewInShell(c, true) }, 1100, 700)
	clickModel(t, tt, "会话模型 Shared model")
	if ch.modelSelector.anchor != "detail" || !tt.Focused("搜索模型") {
		t.Fatal("details did not own focused menu")
	}
	count := 0
	for _, s := range tt.Texts() {
		if s == "搜索模型或渠道…" {
			count++
		}
	}
	if count > 1 {
		t.Fatal("header and detail rendered duplicate menus")
	}
	tt.Type("beta")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ch.model != "beta/shared" || ch.modelSelector.open || ch.input != "keep draft" {
		t.Fatal("detail selection lost draft or did not close")
	}
	if !tt.Focused("会话模型 Shared model") {
		t.Fatal("model selection returned focus to the wrong trigger")
	}
	clickModel(t, tt, "模型 Shared model")
	if ch.modelSelector.anchor != "header" {
		t.Fatal("header could not acquire menu")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.modelSelector.open || !tt.Focused("模型 Shared model") {
		t.Fatal("header Escape lost focus")
	}
}

func TestDetailModelKeepsActualSessionVisible(t *testing.T) {
	ch := selectorFixture()
	ch.rightPanel = panelDetails
	ch.sessionModel = "alpha/second"
	ch.messages = []*message{{id: 1, mine: true, done: true, text: "existing"}}
	tt := ui.NewTester(func(c *ui.Context) { ch.ViewInShell(c, true) }, 1100, 700)
	clickModel(t, tt, "会话模型 Second model")
	clickModel(t, tt, "选择模型 beta/shared")
	if ch.sessionModel != "alpha/second" || len(ch.messages) != 1 {
		t.Fatal("next-session selection changed current session")
	}
	if _, ok := tt.Find("会话模型 Second model"); !ok || !tt.HasText("新会话使用：Shared model") {
		t.Fatal("actual and next model were conflated")
	}
}

func TestDetailsEditorMenuAndEscapes(t *testing.T) {
	ch := selectorFixture()
	ch.rightPanel = panelDetails
	ch.sessionID = "secondary"
	ch.CharacterSettings = func(c *ui.Context) { ui.Button(c, "角色编辑测试") }
	ch.OnOpenCallLogs = func() { t.Fatal("copy ID triggered logs") }
	tt := ui.NewTester(func(c *ui.Context) { ch.ViewInShell(c, true) }, 1100, 700)
	clickModel(t, tt, "编辑角色")
	if !tt.Focused("返回会话详情") {
		t.Fatal("opening editor left focus in the removed overview")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.detailEditing || ch.rightPanel != panelDetails {
		t.Fatal("editor Escape did not return to details")
	}
	tt.Frame()
	if !tt.Focused("编辑角色") {
		t.Fatal("editor Escape did not restore the overview trigger focus")
	}
	clickModel(t, tt, "会话更多操作")
	tt.Advance(theme.ColorFade)
	clickModel(t, tt, "复制会话 ID")
	if tt.Clipboard() != "secondary" || ch.detailMoreOpen {
		t.Fatal("copy ID was not scoped or menu remained open")
	}
	clickModel(t, tt, "会话更多操作")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.detailMoreOpen || ch.rightPanel != panelDetails {
		t.Fatal("menu Escape closed parent panel")
	}
	clickModel(t, tt, "编辑角色")
	clickModel(t, tt, "关闭详情")
	tt.Frame()
	if ch.PanelOpen() || ch.detailEditing {
		t.Fatal("close retained editor state")
	}
	clickModel(t, tt, "会话详情")
	if _, ok := tt.Find("会话模型 Shared model"); !ok {
		t.Fatal("reopen did not return to overview")
	}
}

func TestDetailFolderUsesTargetAndEscapedURL(t *testing.T) {
	ch := New("")
	ch.rightPanel = panelDetails
	ch.projectRoot = filepath.Join(t.TempDir(), "中文 #? folder")
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.rightPanelView(c) }, 400, 580)
	clickModel(t, tt, "打开会话工作文件夹")
	opened := tt.OpenedURLs()
	if len(opened) != 1 {
		t.Fatal("folder did not open")
	}
	u, err := url.Parse(opened[0])
	if err != nil || u.Scheme != "file" || u.Path != filepath.ToSlash(ch.projectRoot) || u.RawQuery != "" || u.Fragment != "" {
		t.Fatalf("folder URL corrupted: %q", opened)
	}
}

func TestDetailEditorEscapeClosesNestedSelectFirst(t *testing.T) {
	ch := selectorFixture()
	ch.rightPanel = panelDetails
	selected := "通用"
	ch.CharacterSettings = func(c *ui.Context) {
		ui.Select(c, &selected, []string{"通用", "研究"}).Label("测试角色用途")
	}
	tt := ui.NewTester(func(c *ui.Context) { ch.ViewInShell(c, true) }, 1100, 700)
	clickModel(t, tt, "编辑角色")
	clickModel(t, tt, "测试角色用途")
	if !tt.HasText("研究") {
		t.Fatal("nested select did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !ch.detailEditing || tt.HasText("研究") || selected != "通用" {
		t.Fatal("Escape closed the editor or changed the selected purpose")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.detailEditing || ch.rightPanel != panelDetails {
		t.Fatal("second Escape did not return to the overview")
	}
}

func TestDetailLayoutNarrowAndPreview(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{380, 1100} {
			ch := selectorFixture()
			ch.rightPanel = panelDetails
			ch.sessionID = "fixture-session"
			ch.projectRoot = "/workspace/mygo-pilot"
			ch.sessions = []sessionMeta{{id: "fixture-session", name: strings.Repeat("发布检查", 12), current: true}}
			ch.CharacterSettings = func(c *ui.Context) { ui.Button(c, "角色编辑测试") }
			tt := ui.NewTester(func(c *ui.Context) { ch.ViewInShell(c, width > 900) }, width, 700)
			tt.SetDark(dark)
			tt.Frame()
			for _, label := range []string{"编辑角色", "会话更多操作", "关闭详情", "会话模型 Shared model", "打开会话工作文件夹"} {
				auditInside(t, tt, label, float32(width), 700)
			}
			clickModel(t, tt, "会话更多操作")
			tt.Advance(theme.ColorFade)
			tt.Frame()
			auditInside(t, tt, "会话操作菜单", float32(width), 700)
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if dir := os.Getenv("DETAIL_AUDIT_DIR"); dir != "" && width == 1100 {
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("details-%v.png", dark)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, tt.Image())
				_ = f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestDetailMenuOrdersAndScopesWorkspaceEntries(t *testing.T) {
	for _, group := range []bool{false, true} {
		ch := New("")
		ch.rightPanel = panelDetails
		kind := "direct"
		if group {
			kind = "group"
		}
		ch.team = &teamConversation{binding: team.Context{Team: "team", ID: "context", Bot: "bot", Name: "Bot", Kind: kind}}
		ch.manager = &Manager{}
		opened := ""
		ch.OnOpenWorkspacePanel = func(kind string) { opened = kind }
		tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.rightPanelView(c) }, 380, 800)
		clickModel(t, tt, "会话更多操作")
		terminal, ok := tt.Find("打开右侧终端")
		if !ok {
			t.Fatal("terminal action missing")
		}
		files, ok := tt.Find("打开右侧文件树")
		if !ok || files.Y <= terminal.Y {
			t.Fatal("files should follow terminal")
		}
		browser, hasBrowser := tt.Find("打开右侧浏览器")
		side, hasSide := tt.Find("打开右侧侧边问答")
		if group {
			if hasBrowser || hasSide {
				t.Fatal("group showed Bot-only browser or side question")
			}
			clickModel(t, tt, "打开右侧终端")
			if opened != "terminal" {
				t.Fatalf("group opened %q", opened)
			}
		} else {
			if !hasBrowser || !hasSide || !(browser.Y < side.Y && side.Y < terminal.Y) {
				t.Fatal("Bot actions do not follow reference order")
			}
			clickModel(t, tt, "打开右侧侧边问答")
			if opened != "detail-side" {
				t.Fatalf("side question lost its details origin: %q", opened)
			}
			clickModel(t, tt, "会话更多操作")
			clickModel(t, tt, "打开右侧浏览器")
			if opened != "detail-browser" {
				t.Fatalf("browser lost its details origin: %q", opened)
			}
		}
	}
}
