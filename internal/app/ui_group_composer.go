package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/team"
	"sable/internal/theme"
)

type groupComposer struct {
	text, request, attempted                                               string
	goalTitle, goalObjective, goalReason, goalID, goalRequest, goalAttempt string
	goalCancel                                                             bool
	handoffCancelID, handoffReason                                         string
	mentions, attemptedMentions                                            []team.GroupMention
	mentionDismissed, mentionPicker                                        string
	mentionHighlight                                                       int
	mentionCaret                                                           int
	mentionSetCaret                                                        bool
}

func (draft *groupComposer) hasMessage() bool {
	return len(draft.mentions) > 0 || strings.TrimSpace(draft.text) != ""
}

func (a *App) groupComposer() *groupComposer {
	u := &a.teamUI
	if u.groupComposers == nil {
		u.groupComposers = map[string]*groupComposer{}
	}
	key := u.teamID + "/" + u.groupOpen
	if u.groupComposers[key] == nil {
		u.groupComposers[key] = &groupComposer{}
	}
	return u.groupComposers[key]
}

func groupMentionToken(text string, caret int) (int, string, bool) {
	runes := []rune(text)
	caret = min(max(caret, 0), len(runes))
	for i := caret - 1; i >= 0; i-- {
		if runes[i] == '\n' {
			break
		}
		if runes[i] == '@' {
			if i > 0 && !unicode.IsSpace(runes[i-1]) && !strings.ContainsRune("（([,，", runes[i-1]) {
				return 0, "", false
			}
			q := string(runes[i+1 : caret])
			if strings.ContainsAny(q, " \t") && len(q) > 20 {
				return 0, "", false
			}
			return i, q, true
		}
	}
	return 0, "", false
}

func groupMentionLabel(m team.GroupMention) string {
	if m.Bot == "" {
		return "all · 全体群成员"
	}
	return m.Name
}

func (a *App) groupComposerBar(c *ui.Context, g team.Group, draft *groupComposer) {
	u := &a.teamUI
	members := []team.GroupMention{{Name: "all"}}
	for _, id := range g.Members {
		for _, b := range u.bots {
			if b.ID == id {
				members = append(members, team.GroupMention{Bot: b.ID, Name: b.Name})
				break
			}
		}
	}
	var focused bool
	card := bizcomponents.PromptBarShell(c, bizcomponents.PromptBarShellOptions{
		Label: "群聊输入区", Mode: bizcomponents.PromptBarModePill, Multiline: len(draft.mentions) > 0 || strings.Contains(draft.text, "\n"),
		MaxWidth: theme.ComposerMaxWidth, MinHeight: theme.ComposerMinHeight, Padding: theme.ChatGlassPadding, Gap: theme.Space2,
	}, func() {
		if len(draft.mentions) > 0 {
			names := make([]string, len(draft.mentions))
			for i, m := range draft.mentions {
				names[i] = groupMentionLabel(m)
			}
			var remove func(int)
			if !u.busy {
				remove = func(i int) {
					draft.mentions = slices.Delete(draft.mentions, i, i+1)
					u.groupComposerRefocus = true
				}
			}
			bizcomponents.MentionTokens(c, names, remove)
		}
		ui.Row(c).FillWidth().AlignItems(ui.End).Gap(theme.Space2).Children(func() {
			mentionButton := components.IconButton(c, components.IconButtonOptions{
				Key: "group-add-mention", Icon: icons.Mention, Label: "点名群成员", Tooltip: "点名群成员 (@)",
				Size: theme.ComposerActionSize, Disabled: u.busy,
			})
			input := ui.TextAreaBase(c.Key("group-editor"), &draft.text).Label("群消息输入").Placeholder("发群消息，或 @成员…").
				Grow(1).Basis(0).MinWidth(0).MarginX(theme.Space2).PaddingY(theme.SpaceHalf).Lines(1, 6).
				FixedLineHeight(theme.ComposerLineHeight).FontSize(theme.FontBody).TextColor(a.pal.Text).Disabled(u.busy)
			focused = input.Focused()
			protectIMEEscape(input)
			if draft.mentionSetCaret {
				input.SetTextSelection(draft.mentionCaret, draft.mentionCaret)
				input.Focus()
				draft.mentionSetCaret = false
			}
			if u.groupComposerRefocus && !u.busy {
				input.Focus()
				u.groupComposerRefocus = false
			}
			selStart, selEnd := input.TextSelection()
			startIdx, query, hasMention := groupMentionToken(draft.text, selEnd)
			key := fmt.Sprintf("%s:%d:%d", draft.text, selStart, selEnd)
			if mentionButton.Clicked() {
				draft.mentionPicker, draft.mentionDismissed, draft.mentionHighlight = key, "", 0
				input.Focus()
			}
			// The button opens a recipient picker without modifying the body or selection.
			manual := draft.mentionPicker == key && input.Focused()
			if manual {
				query = ""
			} else {
				draft.mentionPicker = ""
			}

			var candidates []team.GroupMention
			if manual || hasMention && selStart == selEnd {
				q := strings.ToLower(query)
				for _, m := range members {
					if strings.Contains(strings.ToLower(m.Name), q) || (m.Bot == "" && strings.Contains("全体", q)) {
						candidates = append(candidates, m)
					}
				}
			}
			openMention := input.Focused() && len(candidates) > 0 && draft.mentionDismissed != key
			applyCandidate := func(cand team.GroupMention) {
				runes := []rune(draft.text)
				if !slices.Contains(draft.mentions, cand) {
					draft.mentions = append(draft.mentions, cand)
				}
				if !manual {
					draft.text = string(runes[:startIdx]) + string(runes[selEnd:])
					draft.mentionCaret = startIdx
				} else {
					draft.mentionCaret = selEnd
				}
				draft.mentionPicker = ""
				draft.mentionDismissed = ""
				draft.mentionSetCaret = true
				draft.mentionHighlight = 0
			}
			renderedText := draft.text
			if input.Composing() {
				input.OnTextKey(nil)
			} else {
				input.OnTextKey(func(k ui.TextKey) bool {
					if !u.busy && k.Mods == 0 && k.Key == ui.KeyBackspace && k.Text() == "" && len(draft.mentions) > 0 {
						draft.mentions = draft.mentions[:len(draft.mentions)-1]
						return true
					}
					if openMention && k.Mods == 0 {
						// Input may have advanced since the suggestions were drawn. Never
						// submit or complete a stale selection; let the next frame refresh it.
						if k.Text() != renderedText && (k.Key == ui.KeyEnter || k.Key == ui.KeyTab) {
							return true
						}
						switch k.Key {
						case ui.KeyDown:
							draft.mentionHighlight = (draft.mentionHighlight + 1) % len(candidates)
							return true
						case ui.KeyUp:
							draft.mentionHighlight = (draft.mentionHighlight - 1 + len(candidates)) % len(candidates)
							return true
						case ui.KeyEnter, ui.KeyTab:
							applyCandidate(candidates[draft.mentionHighlight%len(candidates)])
							k.SetText(draft.text)
							return true
						case ui.KeyEscape:
							draft.mentionDismissed = key
							return true
						}
					}
					submit := k.Mods == ui.Cmd || k.Mods == ui.Ctrl || (k.Mods == 0 && !a.displayPrefs.EnterInsertsNewline)
					if k.Key != ui.KeyEnter || !submit {
						return false
					}
					draft.text = k.Text()
					if !u.busy && u.actor != "" && draft.hasMessage() {
						a.sendGroupPost()
						if draft.text == "" {
							k.SetText("")
						}
					}
					return true
				})
			}
			ui.PopoverBase(c.Key("group-mentions"), input, &openMention, func(panel ui.Element) {
				panel.AttachTo(input, ui.AnchorTopStart, ui.AnchorBottomStart).Margin(0, 0, theme.Space1+theme.SpaceHalf, 0).MinWidth(theme.GroupMentionMenuMinWidth)
				popoverSurface(c, panel).Label("群成员点名候选")
				ui.Scroll(c.Key("gm-list")).Scrollbars(false).FillWidth().MaxHeight(theme.ProviderMenuMaxHeight).Children(func() {
					for i, cand := range candidates {
						cand := cand
						label := "@" + groupMentionLabel(cand)
						row := ui.ButtonBase(c.Key("gm-" + cand.Bot)).FillWidth().Height(theme.ControlHeightRow).PaddingX(theme.Space2).Radius(theme.RadiusChip).
							AlignItems(ui.Center).KeepFocus().Label(label)
						if row.Hovered() {
							draft.mentionHighlight = i
						}
						if row.Hovered() || i == draft.mentionHighlight%max(1, len(candidates)) {
							row.Background(a.pal.Press)
						}
						row.Children(func() {
							ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
						})
						if row.Clicked() {
							applyCandidate(cand)
						}
					}
				})
				if panel.OverlayShortcut(0, ui.KeyEscape) {
					draft.mentionDismissed = key
				}
			})
			if a.settingsAction(c, "group-send", "发送", settingsPrimary, u.busy || u.actor == "" || !draft.hasMessage()).Clicked() {
				a.sendGroupPost()
			}
		})
	})
	if focused {
		card.Border(theme.ChatGlassBorder, a.pal.FocusRing)
	}
}
