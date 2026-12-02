package app

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSidebarActionFailureRemainsVisibleOnOtherPages(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a := newDialogTestApp()
			a.chat = a.newChat()
			a.nav = "memory"
			tt := ui.NewTester(a.view, 900, 600)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("搜索会话"); err != nil {
				t.Fatal(err)
			}
			a.chat.SetActionError(errors.New("移动会话失败"))
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleAlert, "操作失败提示"); !ok || !tt.HasText("移动会话失败") || !tt.Focused("搜索会话") {
				t.Fatal("background failure was hidden or stole focus")
			}
			if a.chat.ConnErr() != "" {
				t.Fatal("action failure changed connection status")
			}
			if err := tt.Click("关闭操作提示"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.actionError != "" {
				t.Fatal("dismiss did not clear the notice")
			}
		})
	}
}

func TestActionFailureVisibleWithSettingsAndCollapsedSidebar(t *testing.T) {
	a := newDialogTestApp()
	a.chat = a.newChat()
	a.frame.rail, a.settingsOpen = true, true
	tt := ui.NewTester(a.view, 520, 580)
	tt.Frame()
	if err := tt.Click("搜索设置"); err != nil {
		t.Fatal(err)
	}
	a.chat.SetActionError(errors.New("操作失败"))
	tt.Frame()
	if _, ok := tt.Find("操作失败提示"); !ok || !tt.Focused("搜索设置") {
		t.Fatal("notice is missing or stole focus from settings")
	}
	assertInsideViewport(t, tt, "关闭操作提示", 520, 580)
	if err := tt.Click("关闭操作提示"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.actionError != "" || !a.settingsOpen {
		t.Fatal("notice could not be dismissed without closing settings")
	}
}
