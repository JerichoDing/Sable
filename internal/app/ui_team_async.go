package app

import "github.com/egoist/mygo/ui"

// Async controls retain kit hover/press/focus/disabled states. A pending action
// hands focus to readable progress, then to its retry or successor. Navigation
// invalidates the handoff so a late completion cannot focus a different page.
type teamAsyncFocus struct {
	key    string
	origin teamNavigationOrigin
}

func (a *App) requestTeamAsyncFocus(key string) {
	a.teamUI.asyncFocus = &teamAsyncFocus{key: key, origin: a.teamNavigationOrigin()}
}

func (a *App) finishTeamAsyncFocus(key string) {
	if p := a.teamUI.asyncFocus; p != nil && p.origin.current(a) {
		p.key = key
	} else {
		a.teamUI.asyncFocus = nil
	}
}

func (a *App) teamAsyncRefocus(key string, target ui.Element) {
	p := a.teamUI.asyncFocus
	if p == nil {
		return
	}
	if !p.origin.current(a) {
		a.teamUI.asyncFocus = nil
		return
	}
	if p.key == key && !a.teamUI.busy {
		target.Focus().ScrollIntoView()
		a.teamUI.asyncFocus = nil
	}
}

func (a *App) teamAsyncAction(c *ui.Context, key, title string, kind settingsActionKind, disabled bool) ui.Element {
	b := a.settingsAction(c, key, title, kind, disabled)
	a.teamAsyncRefocus(key, b)
	if b.Clicked() {
		a.requestTeamAsyncFocus(key)
	}
	return b
}

func (a *App) teamAsyncStatus(c *ui.Context) {
	if !a.teamUI.busy {
		return
	}
	status := a.settingsNote(c, "正在处理，请稍候…", a.pal.Muted).Label("团队页面处理状态").Focusable()
	if p := a.teamUI.asyncFocus; p != nil && p.origin.current(a) {
		status.AutoFocus().ScrollIntoView()
	}
}
