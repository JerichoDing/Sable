package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

func writeSearchFile(t *testing.T, root, path, content string) string {
	t.Helper()
	file := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestSearchProjectFilesFindsDeepFilesAndSkipsDependencies(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	writeSearchFile(t, first, "deep/nested/fourth/README.md", "first")
	writeSearchFile(t, first, "node_modules/pkg/README.md", "ignored")
	writeSearchFile(t, first, ".git/README.md", "ignored")
	writeSearchFile(t, second, "docs/readme-notes.md", "second")
	outside := writeSearchFile(t, t.TempDir(), "README.md", "outside")
	if err := os.Symlink(outside, filepath.Join(first, "readme-link.md")); err != nil {
		t.Fatal(err)
	}
	files, err := findProjectFiles(context.Background(), []string{first, second}, "readme")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].relative != filepath.Join("deep", "nested", "fourth", "README.md") || files[1].root != second {
		t.Fatalf("files = %+v", files)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := findProjectFiles(ctx, []string{first}, "readme"); err != context.Canceled {
		t.Fatalf("cancellation = %v", err)
	}
}

func TestFileSearchDiscardsStaleResultsAndRefreshes(t *testing.T) {
	root := t.TempDir()
	writeSearchFile(t, root, "old.md", "old")
	writeSearchFile(t, root, "new.md", "new")
	a := &App{projectRoot: root}
	var work []func() func()
	a.workspaceIOLaunch = func(fn func() func()) { work = append(work, fn) }
	a.searchFileItems("old")
	old := work[0]()
	a.searchFileItems("new")
	newResult := work[1]()
	old()
	if !a.fileSearch.loading || len(a.fileSearch.matches) != 0 {
		t.Fatal("stale query replaced current results")
	}
	newResult()
	items := a.searchFileItems("new")
	if len(items) != 1 || items[0].Title != "new.md" {
		t.Fatalf("items = %+v", items)
	}
	a.resetFileSearch()
	writeSearchFile(t, root, "newer.md", "later")
	a.searchFileItems("new")
	work[2]()()
	if len(a.searchFileItems("new")) != 2 {
		t.Fatal("reopened search did not see new file")
	}
}

func TestFileSearchRetryKeepsQueryAndPartialResults(t *testing.T) {
	for _, rail := range []bool{false, true} {
		t.Run(map[bool]string{false: "sidebar", true: "palette"}[rail], func(t *testing.T) {
			first, second := t.TempDir(), t.TempDir()
			writeSearchFile(t, first, "first-needle.md", "first")
			writeSearchFile(t, second, "second-needle.md", "second")
			hidden := second + "-temporarily-unavailable"
			if err := os.Rename(second, hidden); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Rename(hidden, second) })
			a := newDialogTestApp()
			a.chat = a.newChat()
			a.projectRoot, a.projectRoots, a.frame.rail = first, []string{first, second}, rail
			q := &memoryAsyncQueue{}
			a.workspaceIOLaunch = q.launch
			tt := ui.NewTester(a.view, 880, 680)
			tt.Frame()
			if rail {
				scheduleClick(t, tt, "搜索会话")
			} else if err := tt.Click("搜索会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Type("needle")
			tt.Frame()
			q.complete(t)()
			tt.Frame()
			label, focus, result := "重试搜索文件", "搜索会话", "first-needle.md"
			if rail {
				label, focus, result = "搜索结果 重试搜索文件", "会话搜索词", "搜索结果 first-needle.md"
			}
			if _, ok := tt.Find(label); !ok {
				t.Fatalf("failed search has no retry: %v", tt.Texts())
			}
			if _, ok := tt.Find(result); !ok {
				t.Fatal("partial result was lost")
			}
			if err := os.Rename(hidden, second); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.Focused(focus) || len(q.jobs) != 1 || a.fileSearch.query != "needle" || len(a.fileSearch.matches) != 1 {
				t.Fatal("retry closed search, lost focus, query, or partial result")
			}
			q.complete(t)()
			tt.Frame()
			if a.fileSearch.err != "" || len(a.fileSearch.matches) != 2 {
				t.Fatalf("retry did not find both files: %+v", a.fileSearch.matches)
			}
		})
	}
}

func TestFileSearchRetryHandlesSynchronousCompletion(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	writeSearchFile(t, first, "first-needle.md", "first")
	writeSearchFile(t, second, "second-needle.md", "second")
	hidden := second + "-temporarily-unavailable"
	if err := os.Rename(second, hidden); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(hidden, second) })
	a := &App{projectRoot: first, projectRoots: []string{first, second}}
	items := a.searchFileItems("needle")
	if err := os.Rename(hidden, second); err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.ID == "file:retry" {
			item.Run()
			if a.fileSearch.err != "" || len(a.fileSearch.matches) != 2 {
				t.Fatal("synchronous retry replaced fresh results with stale partial results")
			}
			return
		}
	}
	t.Fatal("failed search has no retry")
}

func TestSidebarFileResultOpensPreview(t *testing.T) {
	root := t.TempDir()
	path := writeSearchFile(t, root, "deep/nested/feature-note.md", "真实文件内容")
	a := newDialogTestApp()
	a.projectRoot, a.projectRoots = root, []string{root}
	tt := ui.NewTester(a.view, 880, 680)
	tt.Frame()
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatal(err)
	}
	tt.Type("feature-note.md")
	tt.Frame()
	item, ok := tt.Access("feature-note.md")
	if !ok || !strings.Contains(item.Description, "deep/nested") {
		t.Fatalf("file suggestion = %+v", item)
	}
	if dir := os.Getenv("FILE_SEARCH_SNAPSHOT_DIR"); dir != "" {
		tt.Advance(theme.ColorFade * 4)
		tt.Frame()
		writeBotIdentityPNG(t, filepath.Join(dir, "file-search.png"), tt.Image())
	}
	if err := tt.Click("feature-note.md"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.nav != "files" || a.previewPath != path || a.preview == nil || a.preview.text != "真实文件内容" {
		t.Fatalf("file preview not opened: %s %s %+v", a.nav, a.previewPath, a.preview)
	}
}

func TestFileSelectionHonorsNavigationAndOtherProject(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	path := writeSearchFile(t, second, "src/other.md", "另一项目")
	a := &App{nav: "chat", projectRoot: first, projectRoots: []string{first, second}}
	var work []func() func()
	a.workspaceIOLaunch = func(fn func() func()) { work = append(work, fn) }
	file := searchFile{root: second, relative: filepath.Join("src", "other.md")}
	a.openSearchFile(file)
	result := work[0]()
	a.navigate("planning")
	result()
	if a.projectRoot != first || a.nav != "planning" {
		t.Fatal("late file result changed navigation")
	}
	a.navigate("chat")
	a.openSearchFile(file)
	work[1]()()
	if a.projectRoot != second || a.nav != "files" || a.previewPath != path {
		t.Fatal("file result did not switch to its project")
	}
	if len(work) < 3 {
		t.Fatal("file preview was not scheduled")
	}
	work[len(work)-1]()()
	if a.preview == nil || a.preview.text != "另一项目" {
		t.Fatalf("preview = %+v", a.preview)
	}
	if !slices.Contains(a.projectRoots, first) {
		t.Fatal("project switch lost original workspace")
	}
}

func TestNewSearchCancelsPendingFileOpen(t *testing.T) {
	for _, rail := range []bool{false, true} {
		t.Run(map[bool]string{false: "sidebar", true: "palette"}[rail], func(t *testing.T) {
			root := t.TempDir()
			writeSearchFile(t, root, "first.md", "first")
			a := newDialogTestApp()
			a.chat = a.newChat()
			a.nav, a.projectRoot, a.projectRoots, a.frame.rail = "chat", root, []string{root}, rail
			q := &memoryAsyncQueue{}
			a.workspaceIOLaunch = q.launch
			tt := ui.NewTester(a.view, 880, 680)
			tt.Frame()
			a.openSearchFile(searchFile{root: root, relative: "first.md"})
			old := q.complete(t)
			if rail {
				scheduleClick(t, tt, "搜索会话")
			} else if err := tt.Click("搜索会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Type("second")
			tt.Frame()
			old()
			tt.Frame()
			focus := "搜索会话"
			if rail {
				focus = "会话搜索词"
			}
			if a.nav != "chat" || a.previewPath != "" || !tt.Focused(focus) {
				t.Fatal("a previous file result interrupted the new search")
			}
		})
	}
}

func TestPendingFileOpenSurvivesItsSearchClosing(t *testing.T) {
	for _, rail := range []bool{false, true} {
		t.Run(map[bool]string{false: "sidebar", true: "palette"}[rail], func(t *testing.T) {
			root := t.TempDir()
			path := writeSearchFile(t, root, "target-note.md", "content")
			a := newDialogTestApp()
			a.chat = a.newChat()
			a.nav, a.projectRoot, a.projectRoots, a.frame.rail = "chat", root, []string{root}, rail
			q := &memoryAsyncQueue{}
			a.workspaceIOLaunch = q.launch
			tt := ui.NewTester(a.view, 880, 680)
			tt.Frame()
			if rail {
				scheduleClick(t, tt, "搜索会话")
			} else if err := tt.Click("搜索会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Type("target-note")
			tt.Frame()
			q.complete(t)()
			tt.Frame()
			label := "target-note.md"
			if rail {
				label = "搜索结果 target-note.md"
			}
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			q.complete(t)()
			if a.nav != "files" || a.previewPath != path {
				t.Fatal("closing the originating search cancelled its selected file")
			}
		})
	}
}

func TestCollapsedSidebarSearchOpensFileWithKeyboard(t *testing.T) {
	root := t.TempDir()
	path := writeSearchFile(t, root, "deep/keyboard-note.md", "键盘文件")
	a := &App{nav: "chat", projectRoot: root, projectRoots: []string{root}}
	a.chat = a.newChat()
	a.frame.rail = true
	tt := ui.NewTester(a.view, 880, 680)
	tt.Frame()
	scheduleClick(t, tt, "搜索会话")
	tt.Frame()
	tt.Type("keyboard-note")
	tt.Frame()
	if _, ok := tt.Find("搜索结果 keyboard-note.md"); !ok {
		t.Fatalf("file missing from search: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.nav != "files" || a.previewPath != path || a.preview == nil || a.preview.text != "键盘文件" {
		t.Fatal("keyboard search did not open file")
	}
}

func TestFileResultRejectsSymlinkReplacementWithoutBreakingChat(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	path := writeSearchFile(t, root, "report.md", "safe")
	foreign := writeSearchFile(t, outside, "foreign.md", "outside")
	a := newDialogTestApp()
	a.projectRoot, a.projectRoots = root, []string{root}
	items := a.searchFileItems("report")
	if len(items) != 1 {
		t.Fatal("expected file result")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreign, path); err != nil {
		t.Fatal(err)
	}
	items[0].Run()
	if a.nav != "files" || a.preview == nil || a.preview.loadErr == "" {
		t.Fatal("unsafe replacement was not reported")
	}
	if a.chat.ConnErr() != "" {
		t.Fatal("file error marked the chat disconnected")
	}
}
