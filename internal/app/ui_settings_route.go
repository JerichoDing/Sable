package app

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/theme"
)

type settingsRouteOrigin struct {
	page                    teamRouteFrame
	parents                 []teamRouteFrame
	form                    *teamFormDraft
	capability              *capabilityDraft
	capabilityMode          string
	tab, focus, destination string
}

func (a *App) settingsScroll(key string) *ui.ScrollState {
	if a.settingsScrolls == nil {
		a.settingsScrolls = map[string]*ui.ScrollState{}
	}
	if a.settingsScrolls[key] == nil {
		a.settingsScrolls[key] = &ui.ScrollState{}
	}
	return a.settingsScrolls[key]
}

func (a *App) openSettingsDestination(destination, focus string) {
	origin := &settingsRouteOrigin{page: a.teamRouteSnapshot(), parents: a.teamUI.routes.Parents(), tab: a.settingsTab, focus: focus, destination: destination}
	if a.teamUI.mode != "" || a.teamUI.groupMode != "" {
		origin.form = a.captureTeamForm()
	}
	if p := a.teamUI.capabilityPages[a.teamUI.teamID]; p != nil && p.editor {
		origin.capability, origin.capabilityMode = p.draft, p.mode
	}
	a.settingsOpen = false
	if destination == "team" {
		a.openTeamHub()
		if a.settingsTab == "group-chats" {
			a.teamUI.tab = 1
		}
	}
	a.nav = destination
	// A top-level team jump resets its routes, but this settings round trip
	// still owns its captured parents, including a previous settings origin.
	a.settingsOrigins.Restore(origin.page.settingsOrigins)
	a.settingsOrigins.Push(origin)
}

func (a *App) returnToSettings(destination string) {
	origin, _ := a.settingsOrigins.Peek()
	if origin == nil || origin.destination != destination || a.nav != destination {
		return
	}
	a.restoreTeamRoute(origin.page)
	a.teamUI.routes.Restore(origin.parents)
	if origin.form != nil {
		kind := "bot"
		if origin.form.groupMode != "" {
			kind = "group"
		}
		key := origin.page.teamID + "\x00" + kind
		d := origin.form
		if pending := a.teamUI.formDrafts[key]; pending != nil {
			same := kind == "bot" && pending.bot.ID == d.bot.ID || kind == "group" && pending.group.ID == d.group.ID
			if same {
				a.restoreTeamForm(pending)
				delete(a.teamUI.formDrafts, key)
			}
		}
		// A missing suspended draft was explicitly saved or discarded in the
		// destination. Do not resurrect the source snapshot on returning.
	}
	if origin.capability != nil {
		p := a.capabilityPage(origin.page.teamID)
		if p.draft == nil && origin.capabilityMode != "edit" {
			p.draft = origin.capability
		}
		if p.draft == origin.capability {
			p.editor, p.mode = true, origin.capabilityMode
		}
	}
	a.settingsTab, a.settingsRefocus = origin.tab, origin.focus
	a.settingsRefocusReady = false
	a.settingsOpen = true
}

// Only a destination's root exposes this exit; child forms consume Escape
// first. Native focus and kit hover/press match the management controls.
func (a *App) settingsReturnHeader(c *ui.Context, destination string) {
	if origin, ok := a.settingsOrigins.Peek(); !ok || origin.destination != destination {
		return
	}
	ui.Row(c).FillWidth().Shrink(0).Padding(topBar(c)+theme.Space3, pagePad, 0, pagePad).Children(func() {
		if a.settingsAction(c, "settings-return", "返回设置", settingsNeutral, destination == "team" && a.teamUI.busy).Label("返回设置").Clicked() {
			a.returnToSettings(destination)
		}
	})
}

func (a *App) managementPageTop(c *ui.Context, destination string) float32 {
	if origin, ok := a.settingsOrigins.Peek(); ok && origin.destination == destination {
		return theme.Space3
	}
	return topBar(c) + theme.Space5
}
