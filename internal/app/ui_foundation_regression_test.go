package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
	"sable/internal/theme"
)

func foundationTester(a *App, w, h int, view func(*ui.Context)) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		c.Root().Background(a.pal.Bg)
		view(c)
	}, w, h)
}

func foundationRect(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing %q", label)
	}
	return r
}

func foundationInside(t *testing.T, r ui.Rect, w, h float32) {
	t.Helper()
	if r.X < 0 || r.Y < 0 || r.W <= 0 || r.H <= 0 || r.X+r.W > w+1 || r.Y+r.H > h+1 {
		t.Errorf("element outside %.0fx%.0f viewport: %+v", w, h, r)
	}
}

func foundationSeparate(t *testing.T, a, b ui.Rect) {
	t.Helper()
	if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
		t.Errorf("controls overlap: %+v and %+v", a, b)
	}
}

func TestFoundationSettingsTailSurvivesLongValue(t *testing.T) {
	a := &App{}
	value := "/Users/" + strings.Repeat("very-long-workspace/", 12)
	tt := foundationTester(a, 360, 120, func(c *ui.Context) {
		a.settingsRow(c, "目录", value, func() { ui.Button(c, "打开").Label("tail-action") })
	})
	tt.Frame()
	r := foundationRect(t, tt, "tail-action")
	foundationInside(t, r, 360, 120)
	if r.W < 48 {
		t.Errorf("tail button was squeezed to %.1f", r.W)
	}
	text := foundationRect(t, tt, value)
	if text.H > theme.ControlHeightRow {
		t.Errorf("path should truncate, not force a multi-line settings row: %+v", text)
	}
	if text.X+text.W > r.X {
		t.Errorf("path overlaps action: path=%+v action=%+v", text, r)
	}
}

func TestFoundationSettingsDraftSurvivesFrames(t *testing.T) {
	t.Run("vault", func(t *testing.T) {
		a := &App{}
		dir := t.TempDir()
		tt := foundationTester(a, 568, 220, a.vaultRootRow)
		tt.Frame()
		if err := tt.Click("Vault 根目录"); err != nil {
			t.Fatal(err)
		}
		tt.Type(dir)
		tt.Frame()
		tt.Frame()
		if err := tt.Click("保存知识库目录"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.vaultPathOverride != dir {
			t.Fatalf("saved vault = %q, want typed %q", a.vaultPathOverride, dir)
		}
	})
	t.Run("sidecar", func(t *testing.T) {
		t.Setenv("MYGO_PI_SIDECAR", "")
		a := &App{}
		binary := filepath.Join(t.TempDir(), "pilot-sidecar")
		if err := os.WriteFile(binary, []byte("fixture"), 0700); err != nil {
			t.Fatal(err)
		}
		tt := foundationTester(a, 568, 220, a.sidecarPathRow)
		tt.Frame()
		if err := tt.Click("Sidecar 程序路径"); err != nil {
			t.Fatal(err)
		}
		tt.Type(binary)
		tt.Frame()
		tt.Frame()
		if err := tt.Click("保存 Sidecar 路径"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.sidecarPathOverride != binary {
			t.Fatalf("saved sidecar = %q", a.sidecarPathOverride)
		}
	})
}

func TestFoundationAttachedInvalidActionNotFocusable(t *testing.T) {
	attachedDirDraft = ""
	t.Cleanup(func() { attachedDirDraft = "" })
	a := &App{}
	tt := foundationTester(a, 568, 200, a.attachedDirsRows)
	tt.Frame()
	if err := tt.Click("添加授权目录"); err != nil {
		t.Fatal(err)
	}
	if tt.Focused("添加授权目录") {
		t.Fatal("invalid Add still accepts keyboard focus")
	}
}

func TestFoundationDirectoryCanCollapse(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "folder", "child.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{projectRoot: dir, workspaceIOLaunch: func(work func() func()) { work()() }}
	tt := foundationTester(a, 648, 400, a.filesView)
	tt.Frame()
	if err := tt.Click("folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("child.txt") {
		t.Fatal("directory did not expand")
	}
	if err := tt.Click("folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("child.txt") {
		t.Fatal("directory cannot collapse on second click")
	}
}

func TestFoundationSelectionPaintedWithoutClock(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, settings := range []bool{false, true} {
			t.Run(strings.Join([]string{map[bool]string{true: "dark", false: "light"}[dark], map[bool]string{true: "settings", false: "sidebar"}[settings]}, "/"), func(t *testing.T) {
				a := &App{nav: "chat", settingsTab: "general"}
				tt := foundationTester(a, 232, 120, func(c *ui.Context) {
					if settings {
						a.settingsTabButton(c, settingsNavTabs[0])
						for _, tab := range settingsNavTabs {
							if tab.id == "data" {
								a.settingsTabButton(c, tab)
							}
						}
					} else {
						a.navItem(c, iconChat, "chat", "会话")
						a.navItem(c, iconFiles, "files", "文件")
					}
				})
				tt.SetDark(dark)
				tt.Frame()
				label := "文件"
				if settings {
					label = "数据与存储"
				}
				r := foundationRect(t, tt, label)
				x, y := 218, int(r.Y+r.H/2)
				before := tt.Image().RGBAAt(x, y)
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Move(231, 119)
				tt.Frame() // no Advance or wall clock: selected layer must be immediate
				after := tt.Image().RGBAAt(x, y)
				if after == before {
					t.Fatalf("selected layer invisible without clock advancement: pixel=%v", after)
				}
				markerLabel := "nav-selected-files"
				if settings {
					if a.settingsTab != "data" {
						t.Fatal("settings selection did not change")
					}
					return // DS settings uses Checked semantics and the selected surface, no extra check glyph.
				}
				marker := foundationRect(t, tt, markerLabel)
				if marker.Y < r.Y || marker.Y+marker.H > r.Y+r.H+1 {
					t.Fatalf("non-color selected marker did not move with choice: marker=%+v choice=%+v", marker, r)
				}
			})
		}
	}
}

func TestFoundationMemoryNarrowActionsReachable(t *testing.T) {
	a := newDialogTestApp()
	a.memSelScope, a.memSelName = "project", "MEMORY.md"
	seedWorkspaceResult(t, &a.memFiles, a.projectRoot, []protocol.MemoryFile{{Scope: "project", Name: "MEMORY.md", Chars: 10}})
	a.memConflict = true
	var versions []string
	for i := range 30 {
		versions = append(versions, "snapshot-"+itoa(i)+".md")
	}
	seedWorkspaceResult(t, &a.memVersions, a.projectRoot, versions)
	a.nav = "memory"
	tt := ui.NewTester(a.view, desktopRegressionWidth, desktopRegressionHeight)
	tt.Frame()
	for _, label := range []string{"memory-editor", "放弃我的修改", "覆盖保存", "归档"} {
		r := foundationRect(t, tt, label)
		foundationInside(t, r, desktopRegressionWidth, desktopRegressionHeight)
		t.Logf("%s: %+v", label, r)
		if label == "memory-editor" && r.H < 160 {
			t.Errorf("editor squeezed below usable height: %+v", r)
		}
		if label == "放弃我的修改" && r.W < 100 {
			t.Errorf("discard action squeezed: %+v", r)
		}
	}
	a.memViewVersion = "20261109-120000.md"
	seedWorkspaceResult(t, &a.memViewContent, a.memViewVersion, "snapshot")
	tt.Frame()
	for _, label := range []string{"恢复此版本", "关闭预览"} {
		r := foundationRect(t, tt, label)
		foundationInside(t, r, desktopRegressionWidth, desktopRegressionHeight)
		if r.W < 80 {
			t.Errorf("snapshot action squeezed: %s=%+v", label, r)
		}
	}
}

func TestFoundationSegmentedImmediateSelection(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a, selected := &App{}, 0
			tt := foundationTester(a, 240, 80, func(c *ui.Context) { segmented(c, &selected, "第一项", "第二项") })
			tt.SetDark(dark)
			tt.Frame()
			r := foundationRect(t, tt, "第二项")
			x, y := int(r.X+2), int(r.Y+r.H/2)
			before := tt.Image().RGBAAt(x, y)
			if err := tt.Click("第二项"); err != nil {
				t.Fatal(err)
			}
			tt.Move(239, 79)
			tt.Frame()
			if selected != 1 {
				t.Fatalf("selection = %d", selected)
			}
			if tt.Image().RGBAAt(x, y) == before {
				t.Fatal("segmented selection has no immediate destination marker")
			}
			tt.Key(0, ui.KeyLeft)
			tt.Frame()
			if selected != 0 {
				t.Fatal("left arrow does not change segment")
			}
		})
	}
}

func TestFoundationMemorySelectionClearsPreviousPreview(t *testing.T) {
	a := &App{}
	a.memoryEditorState = &memoryEditorState{}
	a.memSelScope, a.memSelName = "project", "old.md"
	a.memDraft.Value, a.memRev, a.memViewVersion = "old text", "old rev", "old snapshot"
	seedWorkspaceResult(t, &a.memViewContent, a.memViewVersion, "old snapshot text")
	seedWorkspaceResult(t, &a.memVersions, a.projectRoot, []string{"old snapshot"})
	a.openMemFile("project", "new.md")
	if a.memDraft.Value != "" || a.memRev != "" || a.memViewVersion != "" || a.memViewContent.Current().Data != "" || len(a.memVersions.Current().Data) > 0 {
		t.Fatalf("new selection retains previous file data: draft=%q rev=%q preview=%q", a.memDraft.Value, a.memRev, a.memViewVersion)
	}
}

func TestFoundationFileTreeScrollAndLongPreview(t *testing.T) {
	dir := t.TempDir()
	name := strings.Repeat("long-file-name-", 8) + ".txt"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("preview"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := &fileNode{path: dir, name: "project", dir: true, loaded: true}
	for i := 0; i < 30; i++ {
		root.children = append(root.children, fileNode{path: filepath.Join(dir, "file-"+itoa(i)+".txt"), name: "file-" + itoa(i) + ".txt"})
	}
	root.children = append(root.children, fileNode{path: path, name: name})
	a := &App{projectRoot: dir, fileRoot: root, workspaceIOLaunch: func(work func() func()) { work()() }}
	tt := foundationTester(a, 648, 400, a.filesView)
	tt.Frame()
	first := foundationRect(t, tt, "file-"+root.children[0].path)
	if first.H != theme.ControlHeightRow {
		t.Fatalf("tree row compressed: %+v", first)
	}
	tt.Scroll(100, 250, 0, 2000)
	tt.Frame()
	r := foundationRect(t, tt, "file-"+path)
	foundationInside(t, r, 648, 400)
	if err := tt.Click("file-" + path); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.previewPath != path {
		t.Fatal("last row cannot be activated after scrolling")
	}
	for _, label := range []string{path, "preview"} {
		foundationInside(t, foundationRect(t, tt, label), 648, 400)
	}
}

func TestFoundationWorkspacePathDoesNotSqueezeSwitch(t *testing.T) {
	workspaceDraft.path, workspaceDraft.message = "", ""
	a := &App{projectRoot: "/current", projectRoots: []string{"/current", "/workspace/" + strings.Repeat("long-project/", 20)}}
	tt := foundationTester(a, 360, 200, a.workspaceRows)
	tt.Frame()
	r := foundationRect(t, tt, "切换工作区 "+a.projectRoots[1])
	foundationInside(t, r, 360, 200)
	if r.W < 48 {
		t.Fatalf("switch action squeezed: %+v", r)
	}
	if err := tt.Click("添加工作区并切换"); err != nil {
		t.Fatal(err)
	}
	if tt.Focused("添加工作区并切换") {
		t.Fatal("empty workspace action still focusable")
	}
}

func TestFoundationNavigationKeyboardActivation(t *testing.T) {
	a := &App{nav: "chat"}
	tt := foundationTester(a, 232, 120, func(c *ui.Context) {
		a.navItem(c, iconChat, "chat", "first-navigation")
		a.navItem(c, iconFiles, "files", "second-navigation")
	})
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("second-navigation") {
		t.Fatal("second navigation is not reachable by Tab")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.nav != "files" {
		t.Fatal("Enter did not activate focused navigation")
	}
}

func TestFoundationSegmentedReportsInputChange(t *testing.T) {
	a, selected, changes := &App{}, 0, 0
	tt := foundationTester(a, 240, 80, func(c *ui.Context) {
		if segmented(c, &selected, "first", "second") {
			changes++
		}
	})
	tt.Frame()
	if err := tt.Click("second"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if changes != 1 {
		t.Fatalf("selection change reports=%d, want exactly once", changes)
	}
	tt.Frame()
	if changes != 1 {
		t.Fatal("unrelated repaint repeats selection change")
	}
}

func TestFoundationMemoryFailureStatesRemainReachable(t *testing.T) {
	a := newDialogTestApp()
	a.memSelScope, a.memSelName, a.memDraft.Value, a.memRev = "project", "note.md", "retained draft", "rev"
	a.memConflict = true
	var versions []string
	for i := range 30 {
		versions = append(versions, "version-"+itoa(i))
	}
	seedWorkspaceResult(t, &a.memVersions, a.projectRoot, versions)
	read, _ := a.memVersions.StartLoad(a.projectRoot)
	a.memVersions.FinishError(read, strings.Repeat("backend unavailable ", 20))
	a.nav = "memory"
	tt := ui.NewTester(a.view, desktopRegressionWidth, desktopRegressionHeight)
	tt.Frame()
	for _, label := range []string{"memory-read-error", "memory-read-retry", "memory-editor", "覆盖保存", "归档"} {
		foundationInside(t, foundationRect(t, tt, label), desktopRegressionWidth, desktopRegressionHeight)
	}
	if err := tt.Click("覆盖保存"); err != nil {
		t.Fatal(err)
	}
	if tt.Focused("覆盖保存") || a.memDraft.Value != "retained draft" {
		t.Fatal("failed-read save was not truly disabled")
	}
	a.memViewVersion = "v1"
	version, _ := a.memViewContent.StartLoad(a.memViewVersion)
	a.memViewContent.FinishError(version, strings.Repeat("snapshot unavailable ", 20))
	tt.Frame()
	for _, label := range []string{"memory-version-error", "memory-version-retry", "恢复此版本", "关闭预览"} {
		foundationInside(t, foundationRect(t, tt, label), desktopRegressionWidth, desktopRegressionHeight)
	}
}
