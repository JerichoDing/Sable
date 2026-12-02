package chat

import (
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// Shared by completed reply actions and the hover/focus action on a user row.
// Busy exports disable download only; copying remains available.
func (ch *Chat) messageAction(c *ui.Context, label, title string, glyph *ui.SVG, disabled, confirmed bool) ui.Element {
	b := ui.ButtonBase(c.Key(label)).Label(label).Description(title).Tooltip(title).Size(theme.ChatActionSize, theme.ChatActionSize).
		Shrink(0).Radius(theme.RadiusSmall).Center().Disabled(disabled)
	bg := ui.Transparent
	if !disabled && b.Hovered() {
		bg = ch.pal.Hover
	}
	if !disabled && b.Pressed() {
		bg = ch.pal.Press
	}
	b.Background(components.ColorFade(c, b, "msg-act-bg", bg)).Children(func() {
		if confirmed {
			ui.Icon(c.Key("confirmation"), glyph).Size(theme.ChatActionIcon, theme.ChatActionIcon).TextColor(ch.pal.Success)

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
	b := ch.copyMessageButton(c, m)
	if !row.Hovered() && !row.FocusWithin() {
		b.Opacity(0)
	}
}

func (ch *Chat) copyMessageButton(c *ui.Context, m *message) ui.Element {
	glyph, title := icons.Copy, "复制"
	copied := m.copyFeedback.ActiveIn(c)
	if copied {
		glyph, title = icons.Check, "已复制"
	}
	b := ch.messageAction(c, fmt.Sprintf("复制消息 %d", m.id), title, glyph, false, copied)
	if b.Clicked() {
		c.Services().WriteClipboard(m.text)
		if c.Services().ReadClipboard() == m.text {
			m.copyFeedback.Mark(c)
		} else {
			ch.composer.notice = "复制失败，请重试"
		}
	}
	return b
}

func (ch *Chat) quoteMessageButton(c *ui.Context, m *message) ui.Element {
	b := ch.messageAction(c, fmt.Sprintf("引用消息 %d", m.id), "引用消息", icons.Quote, strings.TrimSpace(m.text) == "" || !m.done, false)
	if b.Clicked() {
		ch.composer.quote = m.text
		ch.composerRefocus = true
		ch.invalidate()
	}
	return b
}

// Keep actions in normal flow. Even at 100% bubble width or on the final
// Markdown line, neither the controls nor their hit targets overlap content.
func (ch *Chat) assistantMessageFooter(c *ui.Context, m *message) {
	ui.Row(c.Key("reply-footer")).Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
		ch.copyMessageButton(c, m)
		ch.quoteMessageButton(c, m)
		ch.messageMoreButton(c, m)
		if ch.messageAction(c, fmt.Sprintf("下载消息 %d", m.id), "下载 Markdown", icons.Download, m.exportBusy, false).Clicked() {
			ch.downloadMessage(m)
		}
	})
	if m.actionError != "" {
		ui.Text(c, m.actionError).Label("message-export-error").FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
	}
}

func (ch *Chat) messageTimestamp(c *ui.Context, m *message) {
	if !m.at.IsZero() {
		ui.Text(c, m.at.Local().Format("15:04")).Label(fmt.Sprintf("message-clock-%d", m.id)).
			FontSize(theme.FontCaption).FixedLineHeight(theme.ChatTimestampLineHeight).TextColor(ch.pal.Muted).
			Tooltip(m.at.Local().Format("2006-01-02 15:04:05 MST"))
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
