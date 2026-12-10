package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"sable/internal/services/settings"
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
	scheduleClick(t, tt, "添加项目文件夹")
	scheduleClick(t, tt, "选择已有文件夹")
	pickErr = errors.New("dialog unavailable")
	finish()
	if a.projectRoot != original || !tt.HasText("dialog unavailable") {
		t.Fatal("picker error lost")
	}
	scheduleClick(t, tt, "选择已有文件夹")
	pickErr, paths = nil, []string{filepath.Join(t.TempDir(), "removed")}
	finish()
	if a.projectRoot != original || !strings.Contains(a.projectCreate.problem, "目录不可访问") {
		t.Fatal("invalid selected directory changed workspace")
	}
	before := a.projectCreate.primary()
	scheduleClick(t, tt, "更改")
	paths = nil
	finish()
	if before != a.projectCreate.primary() || a.projectRoot != original {
		t.Fatal("cancel changed workspace")
	}
}

func TestUnboundFilesPageOpensDirectoryOnlyAfterSelection(t *testing.T) {
	a := newDialogTestApp()
	a.nav, a.chat = "files", nil
	a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "prefs.json"))
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	var selection []string
	var picks int
	a.workspacePicker = func(opts mygo.OpenDialogOptions) ([]string, error) {
		picks++
		if !opts.Directory || opts.Multiple || opts.DefaultPath != "" {
			t.Fatalf("unexpected picker: %+v", opts)
		}
		return selection, nil
	}
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	if !tt.HasText("选择文件夹以浏览文件") || a.fileRoot != nil {
		t.Fatal("files page tried to read a workspace before a folder was selected")
	}
	scheduleClick(t, tt, "选择文件夹")
	saved, err := a.settingsStore.Load()
	if err != nil || picks != 1 || a.chat != nil || a.term != nil || len(saved.ProjectRoots) != 0 || saved.ActiveProjectRoot != "" {
		t.Fatalf("cancel opened a workspace: %+v %v", saved, err)
	}
	selection = []string{root}
	scheduleClick(t, tt, "选择文件夹")
	defer a.chat.Close()
	defer a.term.Close()
	tt.Frame()
	saved, err = a.settingsStore.Load()
	if err != nil || startupWorkspace(saved.ActiveProjectRoot) != root || a.nav != "files" || !tt.HasText("notes.txt") {
		t.Fatalf("did not resume file browsing in the chosen directory: %s %+v %v", a.nav, saved, err)
	}
}
