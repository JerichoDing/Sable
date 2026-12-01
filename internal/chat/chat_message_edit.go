package chat

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type messageEditClient interface {
	EditSessionMessage(context.Context, protocol.EditSessionMessageRequest) error
}

const maxMessageEditBytes = 64 << 10 // Matches the sidecar's UTF-8 limit.

type messageEditState struct {
	open, focus, refocus, busy bool
	id                         int
	epoch                      uint64
	owner, original            string
	text, err                  string
}

func (ch *Chat) editMessageButton(c *ui.Context, m *message) ui.Element {
	s := &ch.messageEdit
	if (s.open || s.refocus) && s.owner != ch.topicOwner() {
		s.open, s.focus, s.refocus = false, false, false
	}
	disabled := !m.done || m.entryID == "" || ch.currentSessionID() == "" || ch.history.loading || ch.messageDeleteBusy || s.busy || ch.runActive || ch.streaming()
	button := ch.messageAction(c, fmt.Sprintf("编辑消息 %d", m.id), "编辑消息", icons.Edit, disabled, false)
	button.Role(ui.RolePopUpButton).Expanded(s.open && s.id == m.id)
	if s.refocus && s.id == m.id {
		button.Focus()
		s.refocus = false
	}
	if button.Clicked() {
		s.epoch++
		s.open, s.focus, s.id = true, true, m.id
		s.owner, s.original, s.text, s.err = ch.topicOwner(), m.text, m.text, ""
	}
	if s.open && s.id == m.id {
		components.Popover(c, button, &s.open, components.PopoverOptions{Key: "edit-message", Width: theme.SidebarWidth, Label: "编辑消息"}, func(panel ui.Element) {
			panel.AttachTo(button, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
			ui.Text(c, "编辑消息").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text)
			ui.Text(c, "修改会更新后续对话中的原始消息；已有回复和压缩摘要不会重新生成。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
			input := components.TextArea(c.Key("edit-message-text"), &s.text, components.TextFieldOptions{Label: "消息内容", Disabled: s.busy, Height: theme.BrowserPreviewHeight / 2}).FillWidth()
			if s.focus {
				input.Focus()
				s.focus = false
			}
			if s.err != "" {
				ui.Text(c, s.err).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
			}
			if len(s.text) > maxMessageEditBytes {
				ui.Text(c, "消息内容不能超过 64 KiB。").FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
			}
			ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
				if textAction(c.Key("cancel-message-edit"), ch.pal, "取消编辑消息", "取消", false, s.busy, false, false).Clicked() {
					s.open = false
					button.Focus()
				}
				if textAction(c.Key("save-message-edit"), ch.pal, "保存消息编辑", "保存", false, s.busy || strings.TrimSpace(s.text) == "" || len(s.text) > maxMessageEditBytes, true, false).Clicked() {
					ch.saveMessageEdit(m)
				}
			})
			if panel.OverlayShortcut(0, ui.KeyEscape) {
				s.open = false
				button.Focus()
			}
		})
	}
	return button
}

func (ch *Chat) saveMessageEdit(m *message) {
	s := &ch.messageEdit
	if s.busy || !s.open || s.id != m.id || s.owner != ch.topicOwner() || strings.TrimSpace(s.text) == "" || len(s.text) > maxMessageEditBytes || ch.messageDeleteBusy || ch.runActive || ch.streaming() {
		return
	}
	owner, root, sessionID, entryID, expected, text, epoch := s.owner, ch.projectRoot, ch.currentSessionID(), m.entryID, s.original, s.text, s.epoch
	var binding *teamConversation
	if ch.team != nil {
		copy := *ch.team
		binding = &copy
	}
	client := ch.SharedClient()
	if ch.manager != nil {
		client = ch.manager.Client()
	}
	s.busy, s.err = true, ""
	ch.launchUIWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var err error
		if client == nil {
			err = fmt.Errorf("会话服务未连接")
		} else if binding != nil {
			if ch.manager == nil {
				err = fmt.Errorf("Bot 会话服务未连接")
			} else if _, host, e := ch.manager.teamConnection(client); e != nil {
				err = e
			} else {
				b := binding.binding
				err = host.EditMessage(ctx, b.Team, binding.actor, b.ID, entryID, expected, text)
			}
		} else if service, ok := client.(messageEditClient); ok {
			err = service.EditSessionMessage(ctx, protocol.EditSessionMessageRequest{ProjectRoot: root, SessionID: sessionID, EntryID: entryID, ExpectedText: expected, Text: text})
		} else {
			err = fmt.Errorf("会话服务不支持编辑消息")
		}
		ch.onMain(func() {
			s.busy = false
			if ch.topicOwner() != owner {
				if err != nil {
					ch.SetActionError(fmt.Errorf("消息编辑失败：%w", err))
				} else if ch.manager != nil {
					ch.manager.Refresh(root)
				}
				ch.invalidate()
				return
			}
			current := s.open && s.epoch == epoch && s.id == m.id
			if err != nil {
				if current {
					s.err = err.Error()
				} else {
					ch.SetActionError(fmt.Errorf("消息编辑失败：%w", err))
				}
			} else {
				for _, existing := range ch.messages {
					if existing == m && existing.entryID == entryID {
						existing.text = text
						break
					}
				}
				if current {
					s.open = false
					if ch.manager == nil || ch.manager.visible[ch] {
						if ch.history.only {
							ch.history.refocus = true
						} else {
							s.refocus = true
						}
					}
				}
				if ch.manager != nil {
					if ch.history.only {
						ch.manager.readHistory(ch, true)
					}
					ch.manager.Refresh(root)
				}
				if ch.OnSessionContentChanged != nil {
					ch.OnSessionContentChanged()
				}
			}
			ch.invalidate()
		})
	})
}
