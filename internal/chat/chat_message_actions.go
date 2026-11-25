package chat

import (
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// Message actions: transparent at rest; reveal on hover/focus/open, neutral
// hover/press, native keyboard focus. Streaming replies have no export action.
func (ch *Chat) messageAction(c *ui.Context, label, title string, glyph *ui.SVG, selected, disabled bool, confirmation ...bool) ui.Element {
	b := ui.ButtonBase(c.Key(label)).Label(label).Tooltip(title).Size(theme.ChatActionSize, theme.ChatActionSize).
		Shrink(0).Radius(theme.RadiusSmall).Center().Disabled(disabled)
	bg := ui.Transparent
	if !disabled && (b.Hovered() || selected) {
		bg = ch.pal.Hover
	}
	if !disabled && b.Pressed() {
		bg = ch.pal.Press
	}
	b.Background(components.ColorFade(c, b, "msg-act-bg", bg)).Children(func() {
		if len(confirmation) > 0 && confirmation[0] {
			icon := ui.Icon(c.Key("confirmation"), glyph).Size(theme.ChatActionIcon, theme.ChatActionIcon).TextColor(ch.pal.Success)
			components.IconEntrance(c, icon)
		} else {
			ui.Icon(c.Key("default"), glyph).Size(theme.ChatActionIcon, theme.ChatActionIcon).TextColor(ch.pal.Muted)
		}
	})
	return b
}

func (ch *Chat) copyMessageAction(c *ui.Context, row ui.Element, m *message) {
	if m.text == "" {
		return
	}
	glyph, title := icons.Copy, "复制"
	copied := m.copyFeedback.ActiveIn(c)
	if copied {
		glyph, title = icons.Check, "已复制"
	}
	b := ch.messageAction(c, fmt.Sprintf("copy-message-%d", m.id), title, glyph, false, false, copied)
	if !row.Hovered() && !row.FocusWithin() {
		b.Opacity(0)
	}
	if b.Clicked() {
		c.Services().WriteClipboard(m.text)
		m.copyFeedback.Mark(c)
	}
}

func (ch *Chat) assistantMessageActions(c *ui.Context, row ui.Element, m *message) {
	if !m.done || m.text == "" {
		return
	}
	tools := ui.Row(c).Absolute().Bottom(0)
	if ch.flatMessages {
		// Keep the flat toolbar below the text so it cannot intercept the
		// last line's link clicks or selection (DS uses a -14-DIP offset).
		tools.Right(0).Bottom(-theme.Space3 - theme.SpaceHalf)
	} else {
		tools.LeftPercent(100).PaddingX(theme.MenuPadding)
	}
	tools.Children(func() {
		glyph := icons.Dots
		copied := m.copyFeedback.ActiveIn(c)
		if copied {
			glyph = icons.Check
		}
		more := ch.messageAction(c, fmt.Sprintf("message-actions-%d", m.id), "更多操作", glyph, m.actionsOpen, m.exportBusy, copied).
			Role(ui.RolePopUpButton).Expanded(m.actionsOpen)
		if copied {
			more.Tooltip("已复制")
		}
		if ch.flatMessages {
			more.Radius(theme.RadiusPill).Border(theme.BorderHairline, ch.pal.Hairline)
			if !more.Hovered() && !more.Pressed() && !m.actionsOpen {
				more.Background(ch.pal.Card)
			}
		}
		if more.Clicked() {
			m.actionsOpen = !m.actionsOpen
		}
		if !row.Hovered() && !row.FocusWithin() && !m.actionsOpen && !m.exportBusy {
			more.Opacity(0)
		}
		ui.PopoverBase(c.Key("message-menu"), more, &m.actionsOpen, func(panel ui.Element) {
			ch.composerAddMenuSurface(c, panel, more, theme.Space1)
			panel.Label("消息操作")
			if ch.composerAddMenuRow(c, fmt.Sprintf("copy-message-%d", m.id), "复制", icons.Copy, false).Clicked() {
				c.Services().WriteClipboard(m.text)
				m.copyFeedback.Mark(c)
				m.actionsOpen = false
			}
			if ch.composerAddMenuRow(c, fmt.Sprintf("download-message-%d", m.id), "下载", icons.Download, m.exportBusy).Clicked() {
				m.actionsOpen = false
				ch.downloadMessage(m)
			}
			if panel.OverlayShortcut(0, ui.KeyEscape) {
				m.actionsOpen = false
				more.Focus()
			}
		})
	})
}

func (ch *Chat) messageTimestamp(c *ui.Context, m *message) {
	if !m.at.IsZero() {
		ui.Text(c, m.at.Local().Format("15:04")).Label(fmt.Sprintf("message-clock-%d", m.id)).
			FontSize(theme.FontCaption).FixedLineHeight(theme.ChatTimestampLineHeight).TextColor(ch.pal.Muted).
			Tooltip(m.at.Local().Format("2006-01-02 15:04:05 MST"))
	}
	if m.actionError != "" {
		ui.Text(c, m.actionError).Label("message-export-error").FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
	}
}

// Capture the selected message before the asynchronous system save dialog.
// Navigation or new stream chunks must not change the file the user approved.
func (ch *Chat) downloadMessage(m *message) {
	if m.exportBusy || !m.done || m.text == "" {
		return
	}
	m.exportBusy, m.actionError = true, ""
	text := m.text
	opts := mygo.SaveDialogOptions{Parent: ch.win, Title: "下载消息", DefaultPath: "message.md", Filters: []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}}}
	go func() {
		err := saveMessageMarkdown(text, func() (string, error) { return mygo.Dialog.Save(opts) }, func(path, text string) error { return os.WriteFile(path, []byte(text), 0600) })
		ch.onMain(func() {
			m.exportBusy = false
			if err != nil {
				m.actionError = "下载失败：" + err.Error()
			}
			ch.invalidate()
		})
	}()
}

func saveMessageMarkdown(text string, choose func() (string, error), write func(string, string) error) error {
	path, err := choose()
	if err != nil || path == "" {
		return err
	}
	return write(path, text)
}

// Share only the visible conversation, in display order. Tool arguments,
// reasoning and attachment bytes are not conversation text and stay excluded.
func (ch *Chat) conversationMarkdown() string {
	var out strings.Builder
	out.WriteString("# " + strings.ReplaceAll(ch.currentTitle(), "\n", " ") + "\n")
	for _, m := range ch.messages {
		if m.text == "" && len(m.files) == 0 {
			continue
		}
		role := "助手"
		if m.mine {
			role = "用户"
		}
		out.WriteString("\n## " + role + "\n\n")
		if m.text != "" {
			out.WriteString(m.text)
			out.WriteString("\n")
		}
		for _, f := range m.files {
			out.WriteString("\n附件：" + strings.ReplaceAll(f.name, "\n", " ") + "\n")
		}
	}
	return out.String()
}
