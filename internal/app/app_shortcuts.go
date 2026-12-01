package app

import (
	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

func (a *App) appShortcuts(c *ui.Context) {
	c.OnShortcut(0, ui.KeyBack, a.back)
	c.OnShortcut(0, ui.KeyForward, a.goForward)
	c.OnShortcut(ui.Cmd, ui.KeyBracketLeft, a.back)
	c.OnShortcut(ui.Cmd, ui.KeyBracketRight, a.goForward)
	c.OnShortcut(ui.Cmd, ui.KeyComma, func() {
		if a.settingsOpen {
			a.settingsOpen = false
		} else {
			a.openSettingsTo("")
		}
	})
	c.OnShortcut(ui.Cmd, ui.KeyF, func() {
		if a.settingsOpen {
			a.settingsSearchBox.Focus(c)
			return
		}
		if a.nav == "chat" && a.chat != nil && a.currentDock() == nil {
			a.chat.OpenTranscriptFind()
		}
	})
	c.OnShortcut(ui.Cmd, ui.KeyK, func() {
		if a.settingsOpen {
			return
		}
		if !a.frameLayout.rail {
			a.sidebarSearchBox.Focus(c)
		} else if a.chat != nil {
			a.chat.OpenNavigationSearch("")
		}
	})
	// Proma-inspired keyboard-first power shortcuts: new session, sidebar toggle,
	// and independent reading/code/terminal font scaling (UI chrome stays crisp).
	c.OnShortcut(ui.Cmd, ui.KeyN, func() {
		if a.settingsOpen {
			return
		}
		a.newSessionFromShortcut()
	})
	c.OnShortcut(ui.Cmd, ui.KeyB, func() {
		if a.settingsOpen {
			return
		}
		a.toggleSidebar()
	})
	// ⌘⇧T floating quick capture for Planning Todos.
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyT, func() {
		a.openPlanningQuickCapture()
	})
	c.OnShortcut(ui.Cmd, ui.KeyEqual, func() { a.adjustReadingFontScale(1) })
	c.OnShortcut(ui.Cmd, ui.KeyMinus, func() { a.adjustReadingFontScale(-1) })
	c.OnShortcut(ui.Cmd, ui.Key0, a.resetReadingFontScale)
}

func (a *App) newSessionFromShortcut() {
	if a.chat == nil {
		return
	}
	a.settingsOpen = false
	a.revealSidebarSessionStatus(false, false)
	a.chat.NewIndependentSession()
	a.sessionsCollapsed = false
	a.navigate("chat")
	a.invalidate()
}

func (a *App) adjustReadingFontScale(delta int) {
	p := a.displayPrefs.Normalized()
	nextBody := theme.NormalizeUserFont(min(max(p.ContentFontSize+delta, theme.UserFontMin), theme.UserFontMax), theme.ContentFontDefault)
	nextCode := theme.NormalizeUserFont(min(max(p.CodeFontSize+delta, theme.UserFontMin), theme.UserFontMax), theme.CodeFontDefault)
	curTerm := theme.NormalizeUserFont(a.terminalFontSize, theme.TerminalFontDefault)
	nextTerm := theme.NormalizeUserFont(min(max(curTerm+delta, theme.UserFontMin), theme.UserFontMax), theme.TerminalFontDefault)
	if nextBody == p.ContentFontSize && nextCode == p.CodeFontSize && nextTerm == curTerm {
		return
	}
	p.ContentFontSize, p.CodeFontSize = nextBody, nextCode
	a.setDisplayPreferences(p)
	a.setTerminalFont(a.terminalFontFamily, nextTerm)
}

func (a *App) resetReadingFontScale() {
	p := a.displayPrefs.Normalized()
	curTerm := theme.NormalizeUserFont(a.terminalFontSize, theme.TerminalFontDefault)
	if p.ContentFontSize == theme.ContentFontDefault && p.CodeFontSize == theme.CodeFontDefault && curTerm == theme.TerminalFontDefault {
		return
	}
	p.ContentFontSize = theme.ContentFontDefault
	p.CodeFontSize = theme.CodeFontDefault
	a.setDisplayPreferences(p)
	a.setTerminalFont(a.terminalFontFamily, theme.TerminalFontDefault)
}

// toggleSidebar is the sole explicit sidebar control. A narrow layout may
// still keep the rail until there is enough room, but the saved preference is
// updated immediately.
func (a *App) toggleSidebar() {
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
