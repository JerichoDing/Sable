package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

func TestConversationDockWidthPersistenceAndCorruptSettings(t *testing.T) {
	a := dockTestApp(t)
	path := filepath.Join(t.TempDir(), "settings.json")
	a.settingsStore = settings.NewStore(path)
	if err := a.settingsStore.Save(settings.Settings{DefaultModel: "keep/model"}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1400, 780)
	openDockFromDetails(t, tt, "文件树")
	dockClick(t, tt, "调整工作面板宽度")
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	s, err := a.settingsStore.Load()
	if err != nil || s.WorkspacePanelWidth != theme.WorkspacePanelWidth+theme.Space2 || s.DefaultModel != "keep/model" {
		t.Fatalf("width preference not saved independently: %+v %v", s, err)
	}
	a.closeConversationDock(a.chat)
	a.openConversationDock(a.chat, "start")
	if a.currentDock().width != s.WorkspacePanelWidth {
		t.Fatal("new workspace lost preference")
	}
	if err := os.WriteFile(path, []byte("broken settings"), 0600); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	dockClick(t, tt, "调整工作面板宽度")
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	data, _ := os.ReadFile(path)
	if string(data) != "broken settings" || a.workspaceWidth != s.WorkspacePanelWidth {
		t.Fatal("failed save overwrote settings or committed preference")
	}
}

func TestConversationDockNarrowEscapeRestoresDraftFocus(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := dockTestApp(t)
		tt := ui.NewTester(a.view, 680, 580)
		tt.SetDark(dark)
		dockClick(t, tt, "消息输入")
		tt.Type("retained draft")
		openDockFromDetails(t, tt, "终端")
		d := a.currentDock()
		terminal := d.tabs[0].terminal.(*fakeDockTerminal)
		if a.frameLayout.inlinePanel {
			t.Fatal("expected compact drawer")
		}
		dockClick(t, tt, "新建面板标签")
		dockClick(t, tt, "新终端 Shell")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if !d.open {
			t.Fatal("nested selector Escape closed workspace")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if d.open || terminal.closed != 0 {
			t.Fatal("drawer Escape disposed live terminal")
		}
		tt.Type(" restored")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		if tt.Clipboard() != "retained draft restored" {
			t.Fatalf("draft/focus lost: %q", tt.Clipboard())
		}
	}
}

func TestConversationDockResizeAndImagePreview(t *testing.T) {
	a := dockTestApp(t)
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 12, 8))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.projectRoot, "preview.png")
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1320, 860)
	openDockFromDetails(t, tt, "文件树")
	d := a.currentDock()
	grip, ok := tt.Find("调整工作面板宽度")
	if !ok {
		t.Fatal("resize grip missing")
	}
	r := grip
	x, y := r.X+r.W/2, r.Y+r.H/2
	before := d.width
	tt.Press(x, y)
	tt.Move(x-80, y)
	tt.Release(x-80, y)
	tt.Frame()
	if d.width != before+80 {
		t.Fatalf("drag width=%v", d.width)
	}
	dockClick(t, tt, "调整工作面板宽度")
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if d.width != before+80-theme.Space2 {
		t.Fatalf("keyboard width=%v", d.width)
	}
	dockClick(t, tt, "file-"+path)
	if _, ok := tt.Find("文件图片预览"); !ok {
		t.Fatal("image preview missing")
	}
	width := d.width
	dockClick(t, tt, "收起工作面板")
	openDockFromDetails(t, tt, "文件树")
	if d.width != width || len(d.tabs) != 2 {
		t.Fatal("reopen lost width or image tab")
	}
}

type fakeDockTerminal struct{ closed int }

func TestConversationDockSplitKeepsTabsAndClosesPinnedPane(t *testing.T) {
	a := dockTestApp(t)
	tt := ui.NewTester(a.view, 1320, 860)
	openDockFromDetails(t, tt, "终端")
	d := a.currentDock()
	terminal := d.tabs[0]
	dockClick(t, tt, "新建面板标签")
	dockClick(t, tt, "工作区文件")
	files := d.tabs[d.active]
	dockClick(t, tt, "分栏工作面板")
	dockClick(t, tt, "展开工作面板")
	if d.splitTab != files || d.tabs[d.active] != terminal {
		t.Fatal("wrong split tabs")
	}
	if _, ok := tt.Find("测试终端"); !ok {
		t.Fatal("terminal missing in split")
	}
	if _, ok := tt.Find("刷新文件树"); !ok {
		t.Fatal("file pane missing in split")
	}
	tt.SetLocale("en")
	for _, percent := range []float32{1, 99} {
		d.splitPercent = percent
		tt.Frame()
		dock := foundationRect(t, tt, "会话工作面板")
		divider := foundationRect(t, tt, "Divider")
		center := divider.X + divider.W/2
		if center-dock.X < theme.WorkspacePanelMinWidth || dock.X+dock.W-center < theme.WorkspacePanelMinWidth {
			t.Fatalf("split %.0f squeezed a pane: divider=%+v dock=%+v", percent, divider, dock)
		}
	}
	tt.SetSize(680, 580)
	tt.Frame()
	if _, ok := tt.Find("刷新文件树"); ok {
		t.Fatal("narrow pane still squeezed two tools")
	}
	if d.splitTab != files {
		t.Fatal("narrow window discarded split preference")
	}
	tt.SetSize(1320, 860)
	tt.SetDark(true)
	tt.Frame()
	if _, ok := tt.Find("刷新文件树"); !ok {
		t.Fatal("wide window did not restore split")
	}
	dockClick(t, tt, "关闭面板标签 文件")
	if d.splitTab != nil || terminal.terminal.(*fakeDockTerminal).closed != 0 {
		t.Fatal("closing pinned pane lost other terminal")
	}
	dockClick(t, tt, "关闭面板标签 "+terminal.title)
	if terminal.terminal.(*fakeDockTerminal).closed != 1 {
		t.Fatal("terminal not closed exactly once")
	}
}

func TestConversationDockShellChoiceKeepsExistingTerminal(t *testing.T) {
	a := dockTestApp(t)
	tt := ui.NewTester(a.view, 1320, 860)
	openDockFromDetails(t, tt, "终端")
	d := a.currentDock()
	first := d.tabs[0]
	if len(d.shells) < 2 {
		t.Skip("no additional shell installed")
	}
	dockClick(t, tt, "新建面板标签")
	dockClick(t, tt, "新终端 Shell")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	selected := d.shell
	if selected == "默认 Shell" {
		t.Fatal("keyboard did not select another shell")
	}
	dockClick(t, tt, "新建终端")
	if len(d.tabs) != 2 || d.tabs[0] != first || first.terminal.(*fakeDockTerminal).closed != 0 {
		t.Fatal("shell selection replaced running terminal")
	}
	if d.tabs[1].title != selected && d.tabs[1].title != selected+" 3" {
		t.Fatalf("title=%q shell=%q", d.tabs[1].title, selected)
	}
}

func (f *fakeDockTerminal) ViewPane(c *ui.Context) {
	ui.Text(c, "retained terminal").Label("测试终端")
}
func (f *fakeDockTerminal) SetFont(string, int) {}
func (f *fakeDockTerminal) Close()              { f.closed++ }

func dockClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}
func dockTestApp(t *testing.T) *App {
	t.Helper()
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	a.chat = a.newChat()
	a.workspaceIOLaunch = func(work func() func()) { work()() }
	a.dockTerminalFactory = func(string) dockTerminal { return &fakeDockTerminal{} }
	t.Cleanup(a.closeConversationDocks)
	return a
}
func openDockFromDetails(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	dockClick(t, tt, "会话详情")
	dockClick(t, tt, "会话更多操作")
	dockClick(t, tt, "打开右侧"+label)
}
func TestConversationDockFileTabsAndRefresh(t *testing.T) {
	a := dockTestApp(t)
	file := filepath.Join(a.projectRoot, "example.md")
	if err := os.WriteFile(file, []byte("# local preview\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1320, 860)
	dockClick(t, tt, "消息输入")
	tt.Type("keep my draft")
	openDockFromDetails(t, tt, "文件树")
	if a.nav != "chat" || a.chat.PanelOpen() || a.currentDock() == nil {
		t.Fatal("file action left chat route or stacked detail pane")
	}
	d := a.currentDock()
	dockClick(t, tt, "file-"+file)
	if len(d.tabs) != 2 || !tt.HasText("local preview") {
		t.Fatal("file did not open as a preview tab")
	}
	dockClick(t, tt, "面板标签 文件")
	dockClick(t, tt, "file-"+file)
	if len(d.tabs) != 2 {
		t.Fatal("reopening file duplicated its tab")
	}
	dockClick(t, tt, "面板标签 文件")
	another := filepath.Join(a.projectRoot, "new.txt")
	if err := os.WriteFile(another, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	dockClick(t, tt, "刷新文件树")
	if _, ok := tt.Find("file-" + another); !ok {
		t.Fatal("refresh did not observe new file")
	}
	dockClick(t, tt, "收起工作面板")
	if a.currentDock() != nil || len(d.tabs) != 2 {
		t.Fatal("collapse discarded file tabs")
	}
	openDockFromDetails(t, tt, "文件树")
	if a.currentDock() != d || len(d.tabs) != 2 {
		t.Fatal("reopen discarded workspace")
	}
	dockClick(t, tt, "关闭面板标签 example.md")
	dockClick(t, tt, "关闭面板标签 文件")
	if a.currentDock() != nil {
		t.Fatal("closing last tab did not restore chat")
	}
	if _, ok := tt.Find("消息输入"); !ok {
		t.Fatal("composer lost after closing workspace")
	}
	dockClick(t, tt, "消息输入")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "keep my draft" {
		t.Fatal("workspace lifecycle lost composer draft")
	}

}

func TestConversationDockStartReusesExistingFileTab(t *testing.T) {
	a := dockTestApp(t)
	tt := ui.NewTester(a.view, 1320, 860)
	openDockFromDetails(t, tt, "文件树")
	d := a.currentDock()
	files := d.tabs[0]
	dockClick(t, tt, "新建面板标签")
	dockClick(t, tt, "工作区文件")
	if len(d.tabs) != 1 || d.tabs[d.active] != files {
		t.Fatal("selecting an existing file tree left an unused start tab")
	}
	dockClick(t, tt, "关闭面板标签 文件")
	if a.currentDock() != nil {
		t.Fatal("unused placeholder prevented closing the workspace")
	}
}
func TestConversationDockTerminalLifecycleAndStart(t *testing.T) {
	a := dockTestApp(t)
	tt := ui.NewTester(a.view, 1320, 860)
	openDockFromDetails(t, tt, "终端")
	d := a.currentDock()
	tab := d.tabs[0]
	terminal := tab.terminal.(*fakeDockTerminal)
	dockClick(t, tt, "新建面板标签")
	if len(d.tabs) != 2 || d.tabs[d.active].kind != "start" {
		t.Fatal("plus did not open start tab")
	}
	dockClick(t, tt, "工作区文件")
	if len(d.tabs) != 2 || d.tabs[d.active].kind != "files" {
		t.Fatal("file choice must replace the start tab")
	}
	dockClick(t, tt, "面板标签 "+tab.title)
	if _, ok := tt.Find("测试终端"); !ok {
		t.Fatal("terminal did not survive tab switch")
	}
	dockClick(t, tt, "展开工作面板")
	if _, ok := tt.Find("消息输入"); ok {
		t.Fatal("expanded workspace still renders chat")
	}
	dockClick(t, tt, "还原工作面板")
	dockClick(t, tt, "收起工作面板")
	if terminal.closed != 0 {
		t.Fatal("collapse killed PTY")
	}
	openDockFromDetails(t, tt, "文件树")
	dockClick(t, tt, "关闭面板标签 "+tab.title)
	if terminal.closed != 1 {
		t.Fatal("close did not release exactly one PTY")
	}
	a.closeConversationDocks()
	if terminal.closed != 1 {
		t.Fatal("shutdown double-closed PTY")
	}
}
func TestConversationDockScopesAndWindowBudget(t *testing.T) {
	a := dockTestApp(t)
	original := a.chat
	a.openConversationDock(original, "files")
	d := a.currentDock()
	originalRoot := d.tabs[0].root
	a.chat = chat.New("")
	a.projectRoot = t.TempDir()
	if a.currentDock() != nil {
		t.Fatal("another session inherited dock")
	}
	a.chat = original
	if a.currentDock() != d || d.tabs[0].root != originalRoot {
		t.Fatal("session switch retargeted file tree")
	}
	tt := ui.NewTester(a.view, 880, 580)
	tt.Frame()
	if !a.frameLayout.inlinePanel {
		t.Fatal("minimum native window unnecessarily hides chat")
	}
	if r := foundationRect(t, tt, "chat-main"); r.W < theme.ChatMinWidth {
		t.Fatalf("squeezed chat: %+v", r)
	}
	if r := foundationRect(t, tt, "会话工作面板"); r.X+r.W > 880 || r.W < theme.WorkspacePanelMinWidth {
		t.Fatalf("clipped workspace %+v", r)
	}
	tt = ui.NewTester(a.view, 1320, 860)
	tt.Frame()
	if dir := os.Getenv("DOCK_AUDIT_DIR"); dir != "" {
		for _, mode := range []string{"light", "dark"} {
			a.appearance = mode
			tt.Frame()
			tt.Advance(theme.ColorFade)
			tt.Frame()
			f, err := os.Create(filepath.Join(dir, "conversation-dock-"+mode+".png"))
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
func TestFilePreviewBoundedAndErrors(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "large.txt")
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 1024*1024+10), 0600); err != nil {
		t.Fatal(err)
	}
	p := readFilePreview(path)
	if !p.tooBig || len(p.text) != 64*1024 || p.loadErr != "" {
		t.Fatalf("bad bounded preview %+v", p)
	}
	if p = readFilePreview(root); p.unsupported == "" {
		t.Fatal("directory accepted as text")
	}
	if err := os.WriteFile(path, []byte{0, 1, 2}, 0600); err != nil {
		t.Fatal(err)
	}
	if p = readFilePreview(path); p.unsupported == "" {
		t.Fatal("binary accepted as text")
	}
	n := &fileNode{path: filepath.Join(root, "missing")}
	n.loadChildren()
	if n.loadErr == nil {
		t.Fatal("unreadable directory indistinguishable from empty")
	}
}

func TestConversationDockSplitCloseReleasesOnlyItsTerminal(t *testing.T) {
	a := dockTestApp(t)
	a.split = true
	a.chats[1] = a.newChat()
	a.openConversationDock(a.chat, "terminal")
	primary := a.currentDock().tabs[0].terminal.(*fakeDockTerminal)
	a.openConversationDock(a.chats[1], "terminal")
	secondary := a.currentDock().tabs[0].terminal.(*fakeDockTerminal)
	a.toggleSplit()
	if primary.closed != 0 || secondary.closed != 1 {
		t.Fatal("split close leaked its PTY or closed the primary PTY")
	}
	if d := a.currentDock(); d == nil || d.tabs[0].terminal != primary {
		t.Fatal("primary workspace did not restore")
	}
}

func TestConversationDockSlowFileReadKeepsControlsAndRejectsStaleTree(t *testing.T) {
	a := dockTestApp(t)
	var jobs []func() func()
	a.workspaceIOLaunch = func(work func() func()) { jobs = append(jobs, work) }
	a.openConversationDock(a.chat, "files")
	d := a.currentDock()
	root := d.tabs[0].tree
	tt := ui.NewTester(a.view, 1320, 860)
	tt.Frame()
	if len(jobs) != 1 || !root.loading || !tt.HasText("正在读取") {
		t.Fatal("opening tree did not defer disk IO")
	}
	dockClick(t, tt, "收起工作面板")
	if a.currentDock() != nil {
		t.Fatal("pending disk IO prevented collapse")
	}
	a.collapseFileNode(root)
	jobs[0]()()
	if root.loaded || root.loading || len(root.children) != 0 {
		t.Fatal("late read reopened cancelled tree")
	}
	a.loadFileChildren(root)
	jobs[1]()()
	if !root.loaded || root.loading {
		t.Fatal("new read did not complete")
	}
	path := filepath.Join(a.projectRoot, "preview.md")
	if err := os.WriteFile(path, []byte("# delayed"), 0600); err != nil {
		t.Fatal(err)
	}
	a.openDockPreview(d, path)
	if !d.tabs[d.active].preview.loading {
		t.Fatal("preview read ran on UI thread")
	}
	d.closeTab(d.active)
	jobs[2]()()
	if len(d.tabs) != 1 {
		t.Fatal("late preview recreated closed tab")
	}
}

func TestConversationDockClosingStartingTerminalReleasesLatePTY(t *testing.T) {
	a := dockTestApp(t)
	var job func() func()
	a.workspaceIOLaunch = func(work func() func()) { job = work }
	terminal := &fakeDockTerminal{}
	root := a.projectRoot
	a.dockTerminalFactory = func(dir string) dockTerminal {
		if dir != root {
			t.Fatal("terminal retargeted to another workspace")
		}
		return terminal
	}
	a.openConversationDock(a.chat, "terminal")
	d := a.currentDock()
	tt := ui.NewTester(a.view, 1320, 860)
	tt.Frame()
	if !tt.HasText("正在启动终端") {
		t.Fatal("PTY creation did not defer")
	}
	dockClick(t, tt, "关闭面板标签 "+d.tabs[0].title)
	a.projectRoot = t.TempDir()
	job()()
	if a.currentDock() != nil || terminal.closed != 1 {
		t.Fatal("late PTY leaked or reopened closed workspace")
	}
}

func TestDetailWorkspaceShortcutsReturnToTheirEntry(t *testing.T) {
	for _, item := range []struct{ label, kind string }{{"打开会话文件", "files"}, {"打开会话终端", "terminal"}} {
		t.Run(item.kind, func(t *testing.T) {
			a := dockTestApp(t)
			tt := ui.NewTester(a.view, 1320, 1600)
			dockClick(t, tt, "消息输入")
			tt.Type("保留草稿")
			dockClick(t, tt, "会话详情")
			dockClick(t, tt, item.label)
			d := a.currentDock()
			if d == nil || !d.returnToDetails || d.tabs[d.active].kind != item.kind {
				t.Fatal("shortcut did not open the owning workspace")
			}
			dockClick(t, tt, "返回会话详情")
			if !a.chat.PanelOpen() || !tt.Focused(item.label) {
				t.Fatal("closing workspace did not restore detail entry focus")
			}
			dockClick(t, tt, "消息输入")
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Key(ui.Cmd, ui.KeyC)
			if tt.Clipboard() != "保留草稿" {
				t.Fatal("workspace shortcut lost the draft")
			}
		})
	}
}
