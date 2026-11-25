package app

import (
	"errors"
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
