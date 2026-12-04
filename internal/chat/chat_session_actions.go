package chat

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// A single popover owns the action for one session and one visible anchor.
type sessionActionState struct {
	open, focus, refocus      bool
	id, root, origin, confirm string
	draft, err                string
	busy                      bool
	epoch                     uint64
}

func (ch *Chat) beginSessionAction(s sessionMeta, origin, action string) {
	root := s.projectRoot
	if root == "" {
		root = ch.projectRoot
	}
	if action == "restore" {
		if ch.manager != nil {
			ch.manager.archiveSession(ch, root, s.id, false, nil)
		}
		return
	}
	ch.sessionActionEpoch++
	ch.sessionActions = sessionActionState{open: true, focus: true, id: s.id, root: root, origin: origin, confirm: action, epoch: ch.sessionActionEpoch}
	if action == "rename" {
		ch.sessionActions.draft = sessionTitle(s)
	}
}

func (ch *Chat) sidebarSessionActions(c *ui.Context, s sessionMeta, origin string, disabled, reveal bool) (ui.Element, bool) {
	state := &ch.sessionActions
	selected := state.open && state.origin == origin && state.id == s.id && state.root == sessionActionRoot(ch, s)
	button := ui.ButtonBase(c.Key("session-actions-" + s.id)).Width(theme.ControlHeightPill).AlignSelf(ui.Stretch).
		Shrink(0).Radius(theme.RadiusInput).Center().Label("会话操作 " + sessionTitle(s)).Tooltip("会话操作").
		Role(ui.RolePopUpButton).Expanded(selected).Disabled(disabled)
	if reveal || selected || button.FocusVisible() || button.Hovered() {
		button.Children(func() { ui.Icon(c, icons.Dots).Size(theme.IconBody, theme.IconBody).TextColor(ch.pal.Muted) })
	} else if s.modified.UnixMilli() > 0 {
		stamp := s.modified.Local().Format("01-02")
		if s.modified.Local().Format("2006-01-02") == ch.now().Local().Format("2006-01-02") {
			stamp = s.modified.Local().Format("15:04")
		}
		button.Children(func() { ui.Text(c, stamp).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine() })
	}
	if button.Clicked() {
		if selected {
			state.open = false
		} else {
			ch.beginSessionAction(s, origin, "")
		}
	}
	ch.sessionActionPopover(c, button, s, origin, disabled)
	return button, selected
}

func sessionActionRoot(ch *Chat, s sessionMeta) string {
	if s.projectRoot != "" {
		return s.projectRoot
	}
	return ch.projectRoot
}

func (ch *Chat) sessionActionPopover(c *ui.Context, anchor ui.Element, s sessionMeta, origin string, disabled bool) {
	state := &ch.sessionActions
	if state.origin != origin || state.id != s.id || state.root != sessionActionRoot(ch, s) {
		return
	}
	if state.refocus {
		anchor.Focus()
		state.refocus = false
	}
	if !state.open {
		return
	}
	components.Popover(c, anchor, &state.open, components.PopoverOptions{Key: "session-action-popover", Width: theme.ComposerAddMenuWidth, Label: "会话操作"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd)
		if state.confirm == "" || state.confirm == "move" {
			panel.Role(ui.RoleMenu).FocusGroup(ui.Vertical)
			if panel.OverlayShortcut(0, ui.KeyEscape) {
				state.open, state.refocus = false, true
				return
			}
		}
		if state.confirm == "" {
			if ch.manager != nil && !s.archived {
				label := "置顶会话"
				if s.pinned {
					label = "取消置顶"
				}
				item := ch.composerAddMenuRow(c, label, label, icons.Pin, ch.manager.archiving[s.id] || state.busy)
				if state.focus {
					item.Focus()
					state.focus = false
				}
				if item.Clicked() {
					state.busy, state.err = true, ""
					epoch := state.epoch
					ch.manager.pinSession(ch, sessionActionRoot(ch, s), s.id, !s.pinned, func(err error) {
						if state.epoch != epoch {
							if err != nil {
								ch.SetActionError(err)
							}
							return
						}
						state.busy = false
						if !state.open {
							if err != nil {
								ch.SetActionError(err)
							}
							return
						}
						if err != nil {
							state.err, state.focus = err.Error(), true
							return
						}
						state.open = false
						if ch.OnSessionPinReveal != nil {
							if origin := ch.OnSessionPinReveal(sessionGroup(s), s.id, state.origin, !s.pinned); origin != "" {
								state.origin, state.refocus = origin, true
							}
						} else if ch.manager.visible[ch] {
							state.refocus = true
						}
					})
				}
			}
			if ch.manager != nil {
				item := ch.composerAddMenuRow(c, "重命名会话", "重命名", icons.Edit, ch.manager.archiving[s.id])
				if state.focus && !(s.archived && state.err != "") {
					item.Focus()
					state.focus = false
				}
				if item.Clicked() {
					state.confirm, state.focus, state.draft, state.err = "rename", true, sessionTitle(s), ""
					return
				}
			}
			if ch.manager != nil {
				item := ch.composerAddMenuRow(c, "移动会话", "移动到项目", icons.Folder, ch.manager.archiving[s.id])
				if item.Clicked() {
					state.confirm, state.focus, state.err = "move", true, ""
					return
				}
			}
			if ch.manager != nil {
				label := "归档会话"
				action := "archive"
				if s.archived {
					label, action = "恢复会话", "restore"
				}
				item := ch.composerAddMenuRow(c, label, label, icons.Archive, ch.manager.archiving[s.id])
				if state.focus {
					item.Focus()
					state.focus = false
				}
				if item.Clicked() {
					if action == "restore" {
						ch.sessionArchiveAction(s, false)
					} else {
						state.confirm, state.focus = action, true
					}
				}
			}
			item := ch.composerAddMenuRow(c, "删除会话", "删除会话", icons.Trash, disabled || s.running || state.busy)
			if state.focus && ch.manager == nil {
				item.Focus()
				state.focus = false
			}
			if item.Clicked() {
				state.confirm, state.focus = "delete", true
			}
			if state.err != "" {
				ui.Text(c, state.err).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
			}
			return
		}
		if state.confirm == "rename" {
			ch.sessionRenameEditor(c, anchor, s)
			return
		}
		if state.confirm == "move" {
			ch.sessionMoveEditor(c, anchor, s)
			return
		}
		action := state.confirm
		verb := "归档"
		description := "归档后可从已归档会话中恢复，消息和草稿会保留。"
		if action == "delete" {
			verb, description = "删除", "删除后无法恢复此会话及其消息。"
		}
		ui.Text(c, verb+"“"+sessionTitle(s)+"”？").FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text).
			FillWidth().MinWidth(0).SingleLine().Ellipsis("…").Tooltip(sessionTitle(s))
		ui.Text(c, description).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
		if state.err != "" {
			ui.Text(c, state.err).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
			cancel := textAction(c.Key("cancel-session-action"), ch.pal, "取消"+verb+"会话", "取消", false, false, false, false)
			if state.focus {
				cancel.Focus()
				state.focus = false
			}
			if cancel.Clicked() {
				state.open = false
				anchor.Focus()
			}
			busy := disabled || (action == "delete" && s.running) || (ch.manager != nil && ch.manager.archiving[s.id])
			variant := components.VariantPrimary
			if action == "delete" {
				variant = components.VariantDanger
			}
			if components.Button(c, components.ButtonOptions{Key: "confirm-session-action", Label: verb, AriaLabel: "确认" + verb + "会话", Variant: variant, Disabled: busy, Sound: ch.Sound}).Clicked() {
				if action == "archive" && ch.manager != nil {
					ch.sessionArchiveAction(s, true)
				} else if action == "delete" && ch.manager != nil {
					state.open = false
					ch.manager.deleteSession(ch, state.root, s.id)
				} else if action == "delete" {
					state.open = false
					ch.deleteSession(s.id)
				}
			}
		})
	})
}

func (ch *Chat) sessionArchiveAction(s sessionMeta, archived bool) {
	state := &ch.sessionActions
	if state.busy {
		return
	}
	state.busy, state.err = true, ""
	epoch := state.epoch
	ch.manager.archiveSession(ch, sessionActionRoot(ch, s), s.id, archived, func(err error) {
		if state.epoch != epoch {
			if err != nil {
				ch.SetActionError(err)
			}
			return
		}
		state.busy = false
		if !state.open {
			if err != nil {
				ch.SetActionError(err)
			}
			return
		}
		if err != nil {
			state.err, state.focus = err.Error(), true
			return
		}
		state.open, state.refocus = false, false
		if ch.OnSessionArchiveReveal != nil {
			if origin := ch.OnSessionArchiveReveal(sessionGroup(s), s.id, state.origin, archived); origin != "" {
				state.origin, state.refocus = origin, true
			}
		} else if ch.manager.visible[ch] {
			state.refocus = true
		}
	})
}

func (ch *Chat) sessionMoveEditor(c *ui.Context, anchor ui.Element, s sessionMeta) {
	state := &ch.sessionActions
	s.projectRoot = state.root
	current := sessionGroup(s)
	var roots []string
	if ch.manager.ProjectRoots != nil {
		roots = slices.Clone(ch.manager.ProjectRoots())
	}
	if current != "" && !slices.Contains(roots, current) {
		roots = append(roots, current)
	}
	ui.Text(c, "移动到项目").FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text)
	ui.Text(c, "工作目录保持为 "+state.root).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).
		FillWidth().MinWidth(0).SingleLine().Ellipsis("…").Tooltip(state.root)
	choose := func(root string) {
		if state.busy {
			return
		}
		if root == current {
			state.open = false
			anchor.Focus()
			return
		}
		state.busy, state.err = true, ""
		epoch := state.epoch
		ch.manager.moveSession(ch, s, root, func(err error) {
			if state.epoch != epoch {
				if err != nil {
					ch.SetActionError(err)
				}
				return
			}
			state.busy = false
			if !state.open || state.confirm != "move" {
				if err != nil {
					ch.SetActionError(err)
				}
				return
			}
			if err != nil {
				state.err = err.Error()
				state.focus = true
				return
			}
			state.open = false
			if state.origin == "pinned" && ch.manager.visible[ch] {
				state.refocus = true
				return
			}
			origin := ""
			if ch.OnSessionMoveReveal != nil {
				origin = ch.OnSessionMoveReveal(current, root, s.id, state.origin, s.pinned)
			} else if ch.manager.visible[ch] && strings.HasPrefix(state.origin, "project-") && !strings.HasPrefix(state.origin, "project-page") {
				origin = "project-" + root
			}
			if origin != "" {
				state.origin, state.refocus = origin, true
			} else if ch.manager.visible[ch] {
				ch.FocusComposer()
			}
		})
	}
	ui.Scroll(c.Key("session-move-targets")).Scrollbars(false).FillWidth().MaxHeight(theme.ProviderMenuMaxHeight).Children(func() {
		item := ch.sessionMoveTarget(c, "移动到独立对话", "独立对话", "", current == "", state.busy)
		if state.focus && (current == "" || !slices.Contains(roots, current)) {
			item.Focus()
			state.focus = false
		}
		if item.Clicked() {
			choose("")
		}
		for _, root := range roots {
			label := ch.projectDisplayName(root)
			if label == "." || label == string(filepath.Separator) {
				label = root
			}
			item := ch.sessionMoveTarget(c, "移动到项目 "+root, label, root, current == root, state.busy)
			if state.focus && current == root {
				item.Focus()
				item.ScrollIntoView()
				state.focus = false
			}
			if item.Clicked() {
				choose(root)
			}
		}
	})
	if state.err != "" {
		ui.Text(c, state.err).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
	}
	if textAction(c.Key("cancel-session-move"), ch.pal, "取消移动会话", "取消", false, state.busy, false, false).Clicked() {
		state.open = false
		anchor.Focus()
	}
}

func (ch *Chat) sessionMoveTarget(c *ui.Context, label, title, path string, selected, disabled bool) ui.Element {
	row := ch.composerMenuButton(c, label, disabled).Role(ui.RoleMenuItemRadio).Checked(selected)
	if path != "" {
		row.Description(path)
		if row.Hovered() && !row.Focused() {
			row.Tooltip(path)
		}
	}
	if selected {
		row.Background(ch.pal.Press)
	}
	row.Children(func() {
		ui.Icon(c, icons.Folder).Size(theme.IconBody, theme.IconBody).TextColor(ch.pal.Text)
		ui.Text(c, title).FontSize(theme.FontSecondary).TextColor(ch.pal.Text).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
		if selected {
			ui.Icon(c, icons.Check).Size(theme.IconBody, theme.IconBody).TextColor(ch.pal.AccentInk)
		}
	})
	return row
}

func (ch *Chat) sessionRenameEditor(c *ui.Context, anchor ui.Element, s sessionMeta) {
	state := &ch.sessionActions
	ui.Text(c, "重命名会话").FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text)
	submit := func() {
		if state.busy {
			return
		}
		name, err := ValidateSessionName(state.draft)
		if err != nil {
			state.err = err.Error()
			return
		}
		state.busy, state.err = true, ""
		epoch := state.epoch
		ch.manager.renameSession(ch, state.root, s.id, name, func(err error) {
			if state.epoch != epoch {
				if err != nil {
					ch.SetActionError(err)
				}
				return
			}
			state.busy = false
			if !state.open || state.confirm != "rename" {
				if err != nil {
					ch.SetActionError(err)
				}
				return
			}
			if err != nil {
				state.err = err.Error()
				return
			}
			state.open = false
			state.refocus = ch.manager.visible[ch]
		})
	}
	input := components.TextInput(c.Key("session-name-input"), &state.draft, components.TextFieldOptions{
		Label: "会话名称", Placeholder: "输入会话名称", Disabled: state.busy, Error: state.err,
		OnChange: func(string) { state.err = "" }, OnSubmit: func(string) { submit() },
	})
	if state.focus {
		input.Focus()
		state.focus = false
	}
	if state.err != "" {
		ui.Text(c, state.err).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
	}
	ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
		if textAction(c.Key("cancel-session-rename"), ch.pal, "取消重命名会话", "取消", false, false, false, false).Clicked() {
			state.open = false
			anchor.Focus()
		}
		if textAction(c.Key("save-session-rename"), ch.pal, "保存会话名称", "保存", false, state.busy, true, false).Clicked() {
			submit()
		}
	})
}
