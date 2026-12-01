package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFilesPageFolderPreviewAndRefresh(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "notes")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "readme.txt")
	if err := os.WriteFile(file, []byte("真实文件内容"), 0600); err != nil {
		t.Fatal(err)
	}
	a := &App{projectRoot: root, workspaceIOLaunch: func(work func() func()) { work()() }}
	tt := ui.NewTester(a.filesView, 900, 800)
	tt.Frame()
	if err := tt.Click("file-" + folder); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.preview == nil || !a.preview.isDir || a.preview.path != folder {
		t.Fatal("directory selection did not show directory preview")
	}
	if err := tt.Click("file-" + file); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.preview == nil || a.preview.isDir || a.preview.text != "真实文件内容" {
		t.Fatal("file preview did not use real content")
	}
	newFile := filepath.Join(root, "added.txt")
	if err := os.WriteFile(newFile, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("刷新文件列表"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("file-" + newFile); !ok {
		t.Fatal("refresh did not discover a new file")
	}
	if a.preview.path != file {
		t.Fatal("refresh discarded the selected preview")
	}
}

func TestFilePreviewRefreshAndRetry(t *testing.T) {
	for _, dark := range []bool{false, true} {
		root := t.TempDir()
		file := filepath.Join(root, "note.txt")
		if err := os.WriteFile(file, []byte("最初内容"), 0600); err != nil {
			t.Fatal(err)
		}
		a := &App{projectRoot: root, workspaceIOLaunch: func(work func() func()) { work()() }}
		tt := ui.NewTester(a.filesView, 900, 800)
		tt.SetDark(dark)
		tt.Frame()
		if err := tt.Click("file-" + file); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := os.WriteFile(file, []byte("更新内容"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("刷新文件预览"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.preview.text != "更新内容" || a.previewPath != file || !tt.Focused("刷新文件预览") {
			t.Fatal("refresh did not update the selected file and retain focus")
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("刷新文件预览"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if _, ok := tt.Find("文件预览错误"); a.preview.loadErr == "" || !ok {
			t.Fatal("refresh did not expose the read failure")
		}
		if err := os.WriteFile(file, []byte("恢复内容"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("刷新文件预览"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.preview.loadErr != "" || a.preview.text != "恢复内容" {
			t.Fatal("retry did not recover the file preview")
		}
	}
}

func TestFilePreviewLateRefreshDoesNotReplaceNewSelection(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "first.txt"), filepath.Join(root, "second.txt")
	for _, file := range []string{first, second} {
		if err := os.WriteFile(file, []byte(filepath.Base(file)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var pending []func() func()
	a := &App{workspaceIOLaunch: func(work func() func()) { pending = append(pending, work) }}
	a.openPreview(first)
	pending[0]()()
	pending = nil
	old := a.preview
	a.reloadFilePreview(old)
	a.openPreview(second)
	pending[1]()()
	pending[0]()()
	if a.preview.path != second || a.preview.text != "second.txt" || a.previewPath != second {
		t.Fatal("late refresh replaced the newer selected file")
	}
}

func TestFilesPageEmptyFolderAndRetry(t *testing.T) {
	for _, dark := range []bool{false, true} {
		root := t.TempDir()
		folder := filepath.Join(root, "notes")
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
		a := &App{projectRoot: root, workspaceIOLaunch: func(work func() func()) { work()() }}
		tt := ui.NewTester(a.filesView, 900, 800)
		tt.SetDark(dark)
		tt.Frame()
		if err := tt.Click("file-" + folder); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if _, ok := tt.Find("空目录 " + folder); !ok {
			t.Fatal("expanded empty folder has no empty state")
		}
		if err := tt.Click("file-" + folder); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := os.Remove(folder); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("file-" + folder); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(folder, "note.txt")
		if err := os.WriteFile(file, []byte("content"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("重试读取目录 " + folder); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if _, ok := tt.Find("file-" + file); !ok {
			t.Fatal("retry did not load recovered directory")
		}
		if a.preview == nil || a.preview.path != folder || !a.preview.isDir {
			t.Fatal("retry lost the selected folder preview")
		}
		if !tt.Focused("file-" + folder) {
			t.Fatal("retry did not return focus to the directory")
		}
	}
}
