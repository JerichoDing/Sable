package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/theme"
)

func folderTestApp(t *testing.T) (*App, *chat.Chat) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.sessionManager.TeamRecordReturn = a.teamRecordReturnAction
	a.projectChats = map[string]*chat.Chat{}
	a.workspaceIOLaunch = func(work func() func()) { work()() }
	a.openTeamBot(a.teamUI.bots[0])
	return a, a.chat
}

func folderTester(a *App, ch *chat.Chat, w, h int, inline bool) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); ch.ViewInShell(c, inline) }, w, h)
}

func openFolderForm(t *testing.T, tt *ui.Tester) {
	t.Helper()
	scheduleClick(t, tt, "打开会话工作文件夹")
	scheduleClick(t, tt, "在其他目录创建 Bot")
}

func navigationInputValue(t *testing.T, tt *ui.Tester, label string) string {
	t.Helper()
	scheduleClick(t, tt, label)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	return tt.Clipboard()
}

func TestWorkingFolderMenuAndLayeredEscapeKeepDraft(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, ch := folderTestApp(t)
		tt := folderTester(a, ch, 700, 800, false)
		tt.SetDark(dark)
		scheduleClick(t, tt, "会话详情")
		panel := foundationRect(t, tt, "session-details-panel")
		tt.Scroll(panel.X+panel.W-theme.Space4, panel.Y+panel.H-theme.Space4, 0, 240)
		tt.Frame()
		scheduleClick(t, tt, "打开会话工作文件夹")
		scheduleClick(t, tt, "复制工作目录路径")
		if tt.Clipboard() != ch.ProjectRoot() {
			t.Fatal("copied another conversation's path")
		}
		scheduleClick(t, tt, "打开会话工作文件夹")
		scheduleClick(t, tt, "在文件管理器中打开")
		opened := tt.OpenedURLs()
		if len(opened) != 1 {
			t.Fatal("folder action did not open exactly one directory")
		}
		u, err := url.Parse(opened[0])
		if err != nil || u.Scheme != "file" || u.Path != filepath.ToSlash(ch.ProjectRoot()) {
			t.Fatal("folder URL changed its owner")
		}
		openFolderForm(t, tt)
		scheduleClick(t, tt, "编辑新工作目录")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("/a/retained/path")
		tt.Advance(theme.MotionSlow * 2)
		tt.Frame()
		foundationInside(t, foundationRect(t, tt, "返回工作目录菜单"), 700, 800)
		deepNavigationPreview(t, tt, fmt.Sprintf("working-folder-%v.png", dark))
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if !ch.BotDetailsVisible() {
			t.Fatal("form Escape closed the detail container")
		}
		if _, ok := tt.Find("工作目录菜单"); !ok {
			t.Fatal("form did not return to its menu")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if !ch.PanelOpen() {
			t.Fatal("menu Escape closed parent details")
		}
		openFolderForm(t, tt)
		if navigationInputValue(t, tt, "编辑新工作目录") != "/a/retained/path" {
			t.Fatal("folder draft lost after Back")
		}
	}
}

func TestWorkingFolderPickerCancelErrorAndLateCompletion(t *testing.T) {
	a, ch := folderTestApp(t)
	tt := folderTester(a, ch, 1400, 1200, true)
	scheduleClick(t, tt, "会话详情")
	openFolderForm(t, tt)
	var pending []func() func()
	a.workspaceIOLaunch = func(work func() func()) { pending = append(pending, work) }
	paths := []string(nil)
	var pickErr error
	a.workspacePicker = func(opts mygo.OpenDialogOptions) ([]string, error) {
		if !opts.Directory || opts.Multiple {
			t.Fatal("picker is not directory-only")
		}
		return paths, pickErr
	}
	for _, failure := range []bool{false, true} {
		if failure {
			pickErr = errors.New("picker failed")
		}
		scheduleClick(t, tt, "选择新的工作目录")
		if len(pending) != 1 {
			t.Fatal("picker did not schedule once")
		}
		// A native sheet can leave focus on the enclosing panel's splitter.
		scheduleClick(t, tt, "调整详情宽度")
		pending[0]()()
		pending = nil
		tt.Frame()
		if !tt.Focused("选择新的工作目录") {
			t.Fatal("picker completion did not restore form focus")
		}
		if navigationInputValue(t, tt, "编辑新工作目录") != ch.ProjectRoot() {
			t.Fatal("picker cancel/error discarded path")
		}
		if _, visible := tt.Find("工作目录错误"); failure && !visible {
			t.Fatal("picker error hidden")
		}
	}
	paths, pickErr = []string{t.TempDir()}, nil
	scheduleClick(t, tt, "选择新的工作目录")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	pending[0]()()
	tt.Frame()
	if !ch.BotDetailsVisible() || a.workspacePicking {
		t.Fatal("late picker reopened form")
	}
	scheduleClick(t, tt, "在其他目录创建 Bot")
	if navigationInputValue(t, tt, "编辑新工作目录") == paths[0] {
		t.Fatal("late picker replaced suspended draft")
	}
}

func TestWorkingFolderPickerSelectionRestoresLayeredEscape(t *testing.T) {
	a, ch := folderTestApp(t)
	tt := folderTester(a, ch, 1400, 900, true)
	scheduleClick(t, tt, "会话详情")
	openFolderForm(t, tt)
	var done func() func()
	a.workspaceIOLaunch = func(fn func() func()) { done = fn }
	path := t.TempDir()
	a.workspacePicker = func(mygo.OpenDialogOptions) ([]string, error) { return []string{path}, nil }
	scheduleClick(t, tt, "选择新的工作目录")
	scheduleClick(t, tt, "调整详情宽度")
	done()()
	tt.Frame()
	if !tt.Focused("选择新的工作目录") {
		t.Fatal("successful picker left focus outside form")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("工作目录菜单"); !ok || !ch.PanelOpen() {
		t.Fatal("picker return Escape skipped the working folder menu")
	}
	scheduleClick(t, tt, "在其他目录创建 Bot")
	if navigationInputValue(t, tt, "编辑新工作目录") != path {
		t.Fatal("selected path lost after back and reopen")
	}
}

func TestWorkingFolderRejectsCurrentDirectoryAlias(t *testing.T) {
	a, ch := folderTestApp(t)
	alias := filepath.Join(t.TempDir(), "目录别名")
	if err := os.Symlink(ch.ProjectRoot(), alias); err != nil {
		t.Fatal(err)
	}
	s := &workingFolderState{path: alias, loaded: true}
	a.applyWorkingFolder(ch, s)
	if s.err != "请选择与当前会话不同的工作目录" || s.busy || s.created.ID != "" {
		t.Fatal("same directory alias started Bot creation")
	}
}

func TestWorkingFolderIMEKeepsEscapeInEditor(t *testing.T) {
	for _, inline := range []bool{false, true} {
		a, ch := folderTestApp(t)
		width := 700
		if inline {
			width = 1400
		}
		tt := folderTester(a, ch, width, 800, inline)
		scheduleClick(t, tt, "会话详情")
		openFolderForm(t, tt)
		scheduleClick(t, tt, "编辑新 Bot 名称")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Compose("nihao", 5)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if _, ok := tt.Find("工作目录表单"); !ok {
			t.Fatal("IME confirmation submitted or left the form")
		}
		tt.Compose("", 0)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("你好")
		tt.Compose("zhongwen", 8)
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if _, ok := tt.Find("工作目录表单"); !ok {
			t.Fatal("IME Escape escaped the form instead of its composition")
		}
		tt.Compose("", 0)
		if got := navigationInputValue(t, tt, "编辑新 Bot 名称"); got != "你好" {
			t.Fatalf("composition cancellation changed committed draft: %q", got)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if _, ok := tt.Find("工作目录菜单"); !ok || !ch.PanelOpen() {
			t.Fatal("Escape after composition did not restore the parent menu")
		}
	}
}

func TestWorkingFolderCreateBotAndReturnToSourceSplit(t *testing.T) {
	a, ch := folderTestApp(t)
	a.chats[1] = a.sessionManager.Open(a.projectRoot, "secondary", nil)
	a.split = true
	secondary := a.chats[1]
	root := t.TempDir()
	a.projectRoots = append(a.projectRoots, root)
	tt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); a.chat.ViewInShell(c, true) }, 1400, 1200)
	scheduleClick(t, tt, "会话详情")
	openFolderForm(t, tt)
	scheduleClick(t, tt, "编辑新工作目录")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(filepath.Join(root, "missing"))
	scheduleClick(t, tt, "创建独立 Bot")
	if _, ok := tt.Find("工作目录错误"); !ok || a.chat != ch || a.chats[1] != secondary {
		t.Fatal("invalid path navigated away or hid error")
	}
	scheduleClick(t, tt, "使用工作目录 "+root)
	scheduleClick(t, tt, "创建独立 Bot")
	if a.chat != ch || !a.split || a.chats[1] != secondary {
		t.Fatal("creating a Bot changed source conversation")
	}
	if !tt.Focused("打开新 Bot 会话") {
		t.Fatal("created result lost keyboard focus with its submit button")
	}
	s, _ := a.teamRuntime.Repository(context.Background())
	teamID, botID := ch.TeamIdentity()
	old, _ := s.Bot(context.Background(), teamID, botID)
	if old.ProjectRoot != ch.ProjectRoot() {
		t.Fatal("creation moved source Bot")
	}
	scheduleClick(t, tt, "打开新 Bot 会话")
	if a.chat == ch || a.chat.ProjectRoot() != root {
		t.Fatalf("new Bot did not open: %s", a.teamUI.err)
	}
	scheduleClick(t, tt, "返回原会话详情")
	if a.chat != ch || !a.split || a.chats[1] != secondary {
		t.Fatal("return lost source split")
	}
	if _, ok := tt.Find("打开新 Bot 会话"); !ok {
		t.Fatal("return lost source directory form")
	}
}

func TestWorkingFolderConflictReloadAndLateCreate(t *testing.T) {
	a, ch := folderTestApp(t)
	root := t.TempDir()
	tt := folderTester(a, ch, 1400, 1200, true)
	scheduleClick(t, tt, "会话详情")
	openFolderForm(t, tt)
	scheduleClick(t, tt, "编辑新工作目录")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(root)
	scheduleClick(t, tt, "编辑新 Bot 名称")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("New independent Bot")
	store, _ := a.teamRuntime.Repository(context.Background())
	teamID, botID := ch.TeamIdentity()
	old, _ := store.Bot(context.Background(), teamID, botID)
	old.Instructions = "updated instructions"
	if err := store.UpdateBot(context.Background(), a.teamUI.actor, old); err != nil {
		t.Fatal(err)
	}
	scheduleClick(t, tt, "创建独立 Bot")
	if _, ok := tt.Find("工作目录错误"); !ok {
		t.Fatal("stale source revision was silently copied")
	}
	if !tt.Focused("创建独立 Bot") {
		t.Fatal("failed creation did not restore submit focus")
	}
	if navigationInputValue(t, tt, "编辑新工作目录") != root {
		t.Fatal("conflict discarded path draft")
	}
	scheduleClick(t, tt, "folder-reload-source")
	if navigationInputValue(t, tt, "编辑新 Bot 名称") != "New independent Bot" {
		t.Fatal("reload overwrote custom name")
	}
	var pending []func() func()
	a.workspaceIOLaunch = func(work func() func()) { pending = append(pending, work) }
	scheduleClick(t, tt, "创建独立 Bot")
	scheduleClick(t, tt, "创建独立 Bot")
	if len(pending) != 1 {
		t.Fatal("repeated click duplicated creation")
	}
	scheduleClick(t, tt, "关闭详情")
	pending[0]()()
	tt.Frame()
	if ch.PanelOpen() || a.chat != ch {
		t.Fatal("late creation reopened or navigated the source")
	}
	bots, _ := store.Bots(context.Background(), teamID)
	found := 0
	for _, bot := range bots {
		if bot.Name == "New independent Bot" {
			found++
			if bot.ProjectRoot != root || bot.Instructions != old.Instructions {
				t.Fatal("copy ignored reloaded source or selected directory")
			}
		}
	}
	if found != 1 {
		t.Fatal("creation did not persist exactly once")
	}
	scheduleClick(t, tt, "会话详情")
	openFolderForm(t, tt)
	if _, ok := tt.Find("打开新 Bot 会话"); !ok {
		t.Fatal("reopen lost completed creation")
	}
}

func TestWorkingFolderOrdinaryConversationReturnsToSource(t *testing.T) {
	a, _ := folderTestApp(t)
	ch := a.sessionManager.Open(a.projectRoot, "ordinary-source", nil)
	a.showExistingOrManagedSession(ch)
	root := t.TempDir()
	a.projectRoots = append(a.projectRoots, root)
	tt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); a.chat.ViewInShell(c, true) }, 1400, 1200)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "打开会话工作文件夹")
	scheduleClick(t, tt, "在其他目录打开新会话")
	scheduleClick(t, tt, "使用工作目录 "+root)
	scheduleClick(t, tt, "打开新会话")
	if a.chat == ch || a.chat.ProjectRoot() != root {
		t.Fatal("new directory did not open an independent conversation")
	}
	scheduleClick(t, tt, "返回原会话详情")
	if a.chat != ch || !tt.Focused("打开新会话") {
		t.Fatal("ordinary conversation return lost its form or focus")
	}
}

func TestWorkingFolderLongListKeepsNarrowBackAndApplyReachable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, ch := folderTestApp(t)
		for i := 0; i < 20; i++ {
			a.projectRoots = append(a.projectRoots, fmt.Sprintf("/projects/%d/%s", i, strings.Repeat("long-directory-", 10)))
		}
		s := &workingFolderState{form: true, loaded: true, source: a.teamUI.bots[0], actor: a.teamUI.actor, name: "copy", path: t.TempDir()}
		tt := foundationTester(a, 320, 580, func(c *ui.Context) { a.workingFolderForm(c, ch, s) })
		tt.SetDark(dark)
		tt.Frame()
		tt.Scroll(290, 480, 0, 20000)
		tt.Frame()
		for _, label := range []string{"返回工作目录菜单", "创建独立 Bot"} {
			foundationInside(t, foundationRect(t, tt, label), 320, 580)
		}
		deepNavigationPreview(t, tt, fmt.Sprintf("working-folder-long-%v.png", dark))
	}
}
