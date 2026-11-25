// Go 壳完善（R-M1.2）：单实例、托盘、关窗隐藏（macOS）、深浅色跟随
// 与窗口状态记忆的装配。三平台差异项见交接文档的手工冒烟清单。
package app

import (
	"runtime"

	"github.com/egoist/mygo"

	"mygo-pilot/internal/assets"
)

// quitting 标记真退出（托盘 Quit 或 Cmd+Q），此时放行窗口关闭。
var quitting bool

// setupShell 装配壳行为（WhenReady 内调用，窗口已存在）。
func (a *App) setupShell() {
	a.setupComputerStop()
	// 应用菜单（R-M2.8）：Cmd+Q 经 quit() 统一清理（sidecar/终端），
	// 不走框架默认 Quit（会遗留子进程——R-M1.2 遗留缺口）。
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{
			Role: mygo.RoleAppMenu,
			Submenu: []*mygo.MenuItem{
				{Role: mygo.RoleAbout},
				mygo.Separator(),
				{
					Label:       "退出 Sable",
					Accelerator: "CmdOrCtrl+Q",
					Click:       func(*mygo.MenuItem, *mygo.Window) { quit(a) },
				},
			},
		},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleWindowMenu},
	}))

	// Dock 点击（macOS 应用图标）唤起与点击微动效：
	// 隐藏态恢复窗口，可见态聚焦窗口并触发 Dock 与应用内三翼旋涡的点击脉冲动效。
	if runtime.GOOS == "darwin" {
		_ = mygo.App.Dock.SetIcon(assets.DockIcon())
	}
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		a.onMain(func() {
			a.clearTrayUnread()
			a.triggerDockClickPulse()
			if !hasVisibleWindows {
				a.win.Restore()
				a.win.Show()
			}
			a.win.Focus()
		})
	})

	// 关窗隐藏（macOS 惯例）：关窗驻留菜单栏，托盘/二次启动唤起；
	// 其余平台保持「关窗即退出」。
	if runtime.GOOS == "darwin" {
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if !quitting {
				e.PreventDefault()
				a.win.Hide()
			}
		})
	} else {
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if !quitting {
				e.PreventDefault()
				quit(a)
			}
		})
	}

	// 二次启动：唤起既有实例的窗口。
	mygo.App.OnSecondInstance(func(args []string, workdir string) {
		a.onMain(func() {
			a.win.Restore()
			a.win.Focus()
		})
	})

	// 托盘：菜单（显示/新建会话/停止电脑控制/退出），点击图标唤起窗口并触发顶部状态栏旋涡旋转脉冲。
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示 Sable", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.onMain(func() {
				a.clearTrayUnread()
				a.triggerTrayClickPulse()
				a.triggerDockClickPulse()
				a.win.Restore()
				a.win.Show()
				a.win.Focus()
			})
		}},
		{Label: "新建会话", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.onMain(func() {
				a.clearTrayUnread()
				a.triggerTrayClickPulse()
				a.triggerDockClickPulse()
				a.win.Restore()
				a.win.Show()
				a.win.Focus()
				a.newSessionFromShortcut()
			})
		}},
		{Label: "停止电脑控制", Click: func(*mygo.MenuItem, *mygo.Window) { a.computerHost().Stop() }},
		mygo.Separator(),
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) {
			quit(a)
		}},
	})
	initFrame, initTemplate := assets.TrayFrame(0, false, assets.TrayBadgeNone)
	if runtime.GOOS != "darwin" {
		initFrame, initTemplate = assets.TrayIcon(false), false
	}
	if tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "main",
		Icon:           initFrame,
		IconIsTemplate: initTemplate,
		ToolTip:        "Sable",
		Menu:           menu,
	}); err == nil {
		a.tray = tray
		var dock dockSink
		if runtime.GOOS == "darwin" {
			dock = mygo.App.Dock
		}
		a.initTrayStatus(tray, dock)
		tray.OnClick(func() {
			a.onMain(func() {
				a.clearTrayUnread()
				a.triggerTrayClickPulse()
				a.triggerDockClickPulse()
				if a.win.IsVisible() {
					a.win.Focus()
				} else {
					a.win.Restore()
					a.win.Show()
					a.win.Focus()
				}
			})
		})
	}
}

// quit 真退出：标记放行关闭 → 清理 → 退出应用。
func quit(a *App) {
	quitting = true
	a.closeTrayStatus()
	mygo.GlobalShortcut.Unregister(computerStopShortcut())
	a.computerHost().Close()
	if a.autoSched != nil {
		a.autoSched.Stop()
	}
	if a.planScheduler != nil {
		a.planScheduler.Stop()
	}
	if a.sessionManager != nil {
		a.sessionManager.Close()
	}
	if a.teamRuntime != nil {
		_ = a.teamRuntime.Close()
	}
	a.closeConversationDocks()
	a.chat.Close()
	a.term.Close()
	a.browserHost().Close()
	mygo.App.Quit()
}
