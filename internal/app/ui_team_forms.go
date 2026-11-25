package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

// Drafts belong to a team, independently of the currently mounted form. Back
// suspends; Cancel explicitly discards. Copy has its own parent edit draft.
type teamFormDraft struct {
	mode, groupMode, teamName, copyID string
	bot                               team.Bot
	group                             team.Group
	role                              int
	copySource                        *teamFormDraft
}

func (a *App) captureTeamForm() *teamFormDraft {
	u := &a.teamUI
	g := u.groupDraft
	g.Members = slices.Clone(g.Members)
	return &teamFormDraft{mode: u.mode, groupMode: u.groupMode, teamName: u.teamName, copyID: u.copyID, bot: u.draft, group: g, role: u.role, copySource: u.copySource}
}

func (a *App) restoreTeamForm(d *teamFormDraft) {
	u := &a.teamUI
	u.formActionFocus = ""
	u.mode, u.groupMode, u.teamName, u.copyID = d.mode, d.groupMode, d.teamName, d.copyID
	u.draft, u.groupDraft, u.role, u.copySource = d.bot, d.group, d.role, d.copySource
	u.deleteID, u.err = "", ""
}

func (a *App) hasTeamDraft(kind string) bool {
	return a.teamUI.formDrafts[a.teamUI.teamID+"\x00"+kind] != nil
}

func (a *App) suspendTeamForms() {
	u := &a.teamUI
	u.formActionFocus = ""
	if u.mode != "" || u.groupMode != "" {
		kind := "bot"
		if u.groupMode != "" {
			kind = "group"
		}
		if u.formDrafts == nil {
			u.formDrafts = map[string]*teamFormDraft{}
		}
		u.formDrafts[u.teamID+"\x00"+kind] = a.captureTeamForm()
		u.mode, u.groupMode, u.deleteID = "", "", ""
		u.avatarOpen, u.modelOpen = false, false
		u.copySource = nil
	}
	if p := u.capabilityPages[u.teamID]; p != nil && p.editor {
		a.leaveCapabilityEditor(p)
	}
}

func (a *App) leaveTeamForm(keep bool) {
	u := &a.teamUI
	if u.busy {
		return
	}
	u.formActionFocus = ""
	if u.mode == "copy" && u.copySource != nil {
		a.restoreTeamForm(u.copySource)
		u.recordFocus = "team-copy"
		return
	}
	kind := "bot"
	if u.groupMode != "" {
		kind = "group"
	}
	u.tab = 0
	if kind == "group" {
		u.tab = 1
	}
	if keep {
		if u.formDrafts == nil {
			u.formDrafts = map[string]*teamFormDraft{}
		}
		u.formDrafts[u.teamID+"\x00"+kind] = a.captureTeamForm()
		u.recordFocus = "team-resume-" + kind
	} else {
		u.recordFocus = "team-bot-new"
		if kind == "group" {
			u.recordFocus = "team-group-new"
		}
	}
	u.mode, u.groupMode, u.deleteID, u.err = "", "", "", ""
	u.avatarOpen, u.modelOpen = false, false
	u.copySource = nil
}

func (a *App) teamDraftActions(c *ui.Context, kind string) {
	u := &a.teamUI
	key := u.teamID + "\x00" + kind
	d := u.formDrafts[key]
	if d == nil {
		return
	}
	label := "继续编辑 Bot"
	if d.mode == "provision" {
		label = "继续创建团队"
	}
	if kind == "group" {
		label = "继续编辑群聊"
	}
	ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
		resume := a.settingsAction(c, "team-resume-"+kind, label, settingsPrimary, u.busy)
		a.teamRecordRefocus("team-resume-"+kind, resume)
		if resume.Clicked() {
			a.restoreTeamForm(d)
			delete(u.formDrafts, key)
		}
		if a.settingsAction(c, "team-discard-"+kind, "放弃未保存草稿", settingsNeutral, u.busy).Clicked() {
			delete(u.formDrafts, key)
			u.recordFocus = "team-" + kind + "-new"
		}
	})
}

// State matrix: nested popup > destructive confirmation > form > source.
// The fixed header is keyboard reachable even when the editor is scrolled.
func (a *App) teamManagementForm(c *ui.Context) bool {
	u := &a.teamUI
	p := a.capabilityPage(u.teamID)
	var body func()
	var back func()
	key, label := "team-bot-form", "返回 Bot 列表"
	switch {
	case u.mode != "":
		body = func() { a.teamBotForm(c) }
		back = func() {
			if u.deleteID != "" {
				u.deleteID = ""
				u.recordFocus = "team-delete"
				return
			}
			a.leaveTeamForm(true)
		}
		if u.mode == "copy" && u.copySource != nil {
			label = "返回 Bot 配置"
		}
	case u.groupMode != "":
		key, label = "team-group-form", "返回群聊列表"
		body, back = func() { a.teamGroupForm(c) }, func() { a.leaveTeamForm(true) }
	case u.tab == 2 && p.editor:
		key, label = "capability-form", "返回能力库"
		body, back = func() { a.capabilityEditor(c, p) }, func() { a.leaveCapabilityEditor(p) }
	default:
		u.formActionFocus = ""
		return false
	}
	a.teamSubpage(c, key, "团队管理表单", func() {
		backButton := a.settingsAction(c, key+"-back", label, settingsNeutral, u.busy).Label(label)
		a.teamAsyncRefocus("capability-editor-entry", backButton)
		if backButton.Clicked() {
			back()
		}
		if u.busy {
			a.settingsNote(c, "正在处理，请稍候…", a.pal.Muted).Label("团队表单处理状态").Focusable().AutoFocus()
		}
		if u.err != "" {
			a.settingsError(c, "团队操作错误", u.err)
		}
	}, body, back)
	return true
}

// Keep a stable focus target while a mutation disables its trigger. Failure
// restores that action; leaving/successfully replacing the form clears it.
func (a *App) teamFormAction(c *ui.Context, key, title string, kind settingsActionKind, disabled bool) bool {
	b := a.settingsAction(c, key, title, kind, disabled)
	if a.teamUI.formActionFocus == key && !a.teamUI.busy && !disabled {
		b.Focus().ScrollIntoView()
		a.teamUI.formActionFocus = ""
	}
	if b.Clicked() {
		a.teamUI.formActionFocus = key
		return true
	}
	return false
}

func suggestedBotName(name, suffix string) string {
	runes := []rune(strings.TrimSpace(name))
	limit := team.BotNameMaxRunes - utf8.RuneCountInString(suffix)
	if len(runes) > limit {
		runes = runes[:limit]
	}
	return strings.TrimSpace(string(runes)) + suffix
}

func botNameError(name string) string {
	if utf8.RuneCountInString(strings.TrimSpace(name)) > team.BotNameMaxRunes {
		return fmt.Sprintf("Bot 名称最多 %d 个字符，请缩短后重试。", team.BotNameMaxRunes)
	}
	return ""
}

func (a *App) leaveCapabilityEditor(p *capabilityPage) {
	p.editor = false
	if p.mode != "edit" {
		p.draft = nil
	}
	a.teamUI.err = ""
	a.teamUI.recordFocus = p.returnFocus
	if p.mode == "edit" || p.returnFocus == "" {
		a.teamUI.recordFocus = "capability-new"
	}
}
