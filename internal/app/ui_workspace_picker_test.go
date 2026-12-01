package app

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestWorkspacePickerKeepsDraftUntilSelectionAndSwitch(t *testing.T) {
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	original := a.projectRoot
	selected := t.TempDir()
	workspaceDraft.path, workspaceDraft.message = "typed draft", ""
	t.Cleanup(func() { workspaceDraft.path, workspaceDraft.message = "", "" })
	var pending []func() func()
	a.workspaceIOLaunch = func(work func() func()) { pending = append(pending, work) }
	var paths []string
	var pickErr error
	a.workspacePicker = func(opts mygo.OpenDialogOptions) ([]string, error) {
		if !opts.Directory || opts.Multiple || opts.DefaultPath != original {
			t.Fatal("picker did not constrain selection to a workspace directory")
		}
		return paths, pickErr
	}
	a.settingsOpen, a.settingsTab = true, "data"
	tt := ui.NewTester(a.view, 1180, 780)
	finish := func() { pending[0]()(); pending = pending[1:]; tt.Frame() }
	dockClick(t, tt, "选择工作区文件夹")
	dockClick(t, tt, "选择工作区文件夹")
	if len(pending) != 1 {
		t.Fatal("repeated click stacked native dialogs")
	}
	finish()
	if workspaceDraft.path != "typed draft" || a.workspacePicking {
		t.Fatal("cancel discarded draft or left picker busy")
	}
	dockClick(t, tt, "选择工作区文件夹")
	pickErr = errors.New("picker unavailable")
	finish()
	if workspaceDraft.path != "typed draft" || !tt.HasText("选择文件夹失败：picker unavailable") {
		t.Fatal("failure hid error or cleared draft")
	}
	dockClick(t, tt, "选择工作区文件夹")
	paths, pickErr = []string{selected}, nil
	finish()
	if workspaceDraft.path != selected || a.projectRoot != original || workspaceDraft.message != "" {
		t.Fatal("selection must update draft without switching workspace")
	}
	dockClick(t, tt, "添加工作区并切换")
	if a.projectRoot != selected || workspaceDraft.path != "" {
		t.Fatal("explicit apply did not switch selected workspace")
	}
	a.chat.Close()
	if a.term != nil {
		a.term.Close()
	}
}

func TestSidebarProjectPickerReportsErrorsAndPreservesCurrentProject(t *testing.T) {
	a := newDialogTestApp()
	original := t.TempDir()
	a.projectRoot, a.projectRoots = original, []string{original}
	var pending func() func()
	a.workspaceIOLaunch = func(work func() func()) { pending = work }
	var paths []string
	var pickErr error
	a.workspacePicker = func(mygo.OpenDialogOptions) ([]string, error) { return paths, pickErr }
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	finish := func() {
		t.Helper()
		if pending == nil {
			t.Fatal("picker was not launched")
		}
		pending()()
		pending = nil
		tt.Frame()
	}
	if err := tt.Click("添加项目文件夹"); err != nil {
		t.Fatal(err)
	}
	pickErr = errors.New("dialog unavailable")
	finish()
	if a.projectRoot != original || a.workspacePicking || !strings.Contains(a.actionError, "选择项目文件夹失败：dialog unavailable") || !tt.HasText("选择项目文件夹失败：dialog unavailable") {
		t.Fatal("picker failure was hidden or changed the current project")
	}
	if err := tt.Click("关闭操作提示"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("添加项目文件夹"); err != nil {
		t.Fatal(err)
	}
	pickErr, paths = nil, []string{filepath.Join(t.TempDir(), "removed")}
	finish()
	if a.projectRoot != original || a.workspacePicking || !strings.Contains(a.actionError, "切换项目文件夹失败：工作区不是目录") || !tt.HasText(a.actionError) {
		t.Fatal("invalid selected directory was hidden or changed the current project")
	}
	if err := tt.Click("关闭操作提示"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("添加项目文件夹"); err != nil {
		t.Fatal(err)
	}
	paths = nil
	finish()
	if a.actionError != "" || a.projectRoot != original || a.workspacePicking {
		t.Fatal("cancel should leave the project and error state unchanged")
	}
}
