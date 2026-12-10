package app

import "github.com/egoist/mygo/ui"

// Scope navigation commands to the workspace. MyGo consumes them in the top modal.
func (a *App) workspaceShortcuts(c *ui.Context) {
	if a.settingsOpen || a.projectCreate != nil || a.planEdit != nil {
		return
	}
	pressed := func(key ui.Key) bool {
		return (c.Shortcut(ui.Cmd, key) || c.Shortcut(ui.Ctrl, key)) && !c.ShortcutRepeated()
	}
	switch {
	case pressed(ui.KeyB):
		a.toggleSidebar()
	case pressed(ui.KeyK):
		a.frame.overlay = false
		if a.chat != nil {
			a.chat.OpenNavigationSearch("")
		}
	case pressed(ui.KeyN):
		a.newIndependentSession()
	}
}

func (a *App) newIndependentSession() {
	if a.chat == nil {
		a.navigate("chat")
		a.chooseWorkspaceDirectoryAndSwitch()
		return
	}
	a.settingsOpen = false
	a.revealSidebarSessionStatus(false, false)
	a.chat.NewIndependentSession()
	a.sessionsCollapsed = false
	a.navigate("chat")
	a.invalidate()
}

// toggleSidebar is the sole explicit sidebar control. A narrow layout may
// still keep the rail until there is enough room, but the saved preference is
// updated immediately.
func (a *App) toggleSidebar() {
	if a.frame.narrow {
		a.frame.overlay = !a.frame.overlay
		a.invalidate()
		return
	}
	if a.frameLayout.rail {
		a.frame.rail = false
		a.frame.sidebarPriority = true
	} else {
		a.frame.rail = true
		a.frame.sidebarPriority = false
	}
	a.saveFramePreference()
	a.invalidate()
}
