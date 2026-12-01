package chat

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/appenv"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/messagelink"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type topicClient interface {
	ListSessionTopics(context.Context, protocol.SessionTopicsRequest) (protocol.SessionTopicsResponse, error)
	CreateSessionTopic(context.Context, protocol.CreateSessionTopicRequest) (protocol.CreateSessionTopicResponse, error)
	DeleteSessionTopic(context.Context, protocol.DeleteSessionTopicRequest) error
}

type messageMenuState struct {
	open, focus, refocus bool
	confirm              bool
	err                  string
	id                   int
	text                 string
	mine                 bool
}

type topicUIState struct {
	open, create, share, busy, focus        bool
	toolsOrigin, toolsRefocus, detailOrigin bool
	deleteRefocus                           bool
	confirm                                 bool
	owner                                   string
	selected                                string
	name, text, err                         string
	shareCopyStatus                         string
	shareCopyPending                        bool
	shareEpoch                              uint64
	mine                                    bool
	topics                                  []protocol.SessionTopic
	epoch                                   uint64
}

func (ch *Chat) topicOwner() string {
	owner := ch.projectRoot + "\x00" + ch.currentSessionID()
	if ch.team != nil {
		owner += "\x00" + ch.team.binding.Team + "\x00" + ch.team.binding.ID + "\x00" + ch.team.actor
	}
	return owner
}

func (ch *Chat) messageMoreButton(c *ui.Context, m *message) ui.Element {
	state := &ch.messageMenu
	selected := state.open && state.id == m.id
	b := ch.messageAction(c, fmt.Sprintf("消息操作 %d", m.id), "消息操作", icons.Dots, strings.TrimSpace(m.text) == "" || !m.done, false)
	b.Role(ui.RolePopUpButton).Expanded(selected)
	if state.refocus && state.id == m.id {
		b.Focus()
		state.refocus = false
	}
	if b.Clicked() {
		if selected {
			state.open = false
		} else {
			ch.topicUI.create = false
			*state = messageMenuState{open: true, focus: true, id: m.id, text: m.text, mine: m.mine}
		}
	}
	if state.open && state.id == m.id {
		width := theme.ComposerAddMenuWidth
		if ch.topicUI.create || state.confirm {
			width = theme.SidebarWidth
		}
		components.Popover(c, b, &state.open, components.PopoverOptions{Key: "message-actions", Width: width, Label: "消息操作菜单"}, func(panel ui.Element) {
			panel.AttachTo(b, ui.AnchorBottomEnd, ui.AnchorTopEnd)
			s := &ch.topicUI
			if state.confirm {
				ui.Text(c, "删除消息？").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text)
				ui.Text(c, "这条消息会从当前会话中移除。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
				if state.err != "" {
					ui.Text(c, state.err).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
				}
				ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
					cancel := textAction(c.Key("cancel-message-delete"), ch.pal, "取消删除消息", "取消", false, ch.messageDeleteBusy, false, false)
					if state.focus {
						cancel.Focus()
						state.focus = false
					}
					if cancel.Clicked() {
						state.confirm, state.open = false, false
						b.Focus()
					}
					components.Button(c, components.ButtonOptions{Key: "confirm-message-delete", Label: "删除", AriaLabel: "确认删除消息", Variant: components.VariantDanger, Size: components.SizeCompact, Disabled: ch.messageDeleteBusy, OnClick: func() { ch.deleteMessage(m) }})
				})
			} else if s.create {
				ui.Text(c, "创建话题").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text)
				ui.Text(c, "话题名称").FontSize(theme.FontCaption).TextColor(ch.pal.Text)
				input := components.TextInput(c.Key("topic-name"), &s.name, components.TextFieldOptions{Label: "话题名称", Placeholder: "给这段讨论起个名字", Disabled: s.busy, Error: s.err, OnChange: func(string) { s.err = "" }, OnSubmit: func(string) { ch.createTopic() }})
				if s.focus {
					input.Focus()
					s.focus = false
				}
				if s.err != "" {
					ui.Text(c, s.err).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
				}
				ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
					if textAction(c.Key("cancel-topic-create"), ch.pal, "取消创建话题", "取消", false, s.busy, false, false).Clicked() {
						s.create, state.open = false, false
						b.Focus()
					}
					if textAction(c.Key("save-topic-create"), ch.pal, "保存话题", "创建", false, s.busy, true, false).Clicked() {
						ch.createTopic()
					}
				})
			} else {
				share := ch.composerAddMenuRow(c, "分享消息", "分享预览", icons.Share, false)
				if state.focus {
					share.Focus()
					state.focus = false
				}
				if share.Clicked() {
					s.shareEpoch++
					s.shareCopyStatus, s.shareCopyPending = "", false
					s.owner, s.text, s.mine = ch.topicOwner(), state.text, state.mine
					s.share, state.open = true, false
				}
				if ch.composerAddMenuRow(c, "创建话题", "创建话题", icons.FileText, ch.currentSessionID() == "" || s.busy).Clicked() {
					s.owner, s.text, s.mine = ch.topicOwner(), state.text, state.mine
					s.name, s.err, s.create, s.focus = "", "", true, true
				}
				if ch.composerAddMenuRow(c, "复制消息链接", "复制消息链接", icons.Copy, m.entryID == "" || ch.currentSessionID() == "" || (ch.CanCopyMessageLink != nil && !ch.CanCopyMessageLink())).Clicked() {
					loc := messagelink.Location{ProjectRoot: ch.projectRoot, SessionID: ch.currentSessionID(), EntryID: m.entryID}
					if ch.team != nil {
						loc.TeamID, loc.ContextID = ch.team.binding.Team, ch.team.binding.ID
					}
					link, err := messagelink.Encode(appenv.Current(), loc)
					if err != nil {
						ch.SetStatusError(err)
					} else {
						c.Services().WriteClipboard(link)
						m.linkFeedback.Mark(c)
					}
					state.open = false
					state.refocus = true
				}
				unavailable := m.entryID == "" || ch.history.loading || ch.messageDeleteBusy || ch.messageEdit.busy || ch.runActive || ch.streaming()
				if ch.composerAddMenuRow(c, "删除消息", "删除消息", icons.Trash, unavailable).Clicked() {
					state.confirm, state.focus, state.err = true, true, ""
				}
			}
			if panel.OverlayShortcut(0, ui.KeyEscape) {
				s.create, state.confirm, state.open = false, false, false
				b.Focus()
			}
		})
	}
	if m.linkFeedback.ActiveIn(c) {
		ui.Text(c, "链接已复制").Label("消息链接已复制").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
	}
	return b
}

func (ch *Chat) topicOperation(work func(context.Context, Client) (func(), error)) {
	s := &ch.topicUI
	if s.busy {
		return
	}
	s.busy, s.err = true, ""
	s.epoch++
	epoch, owner := s.epoch, s.owner
	client := ch.SharedClient()
	if ch.manager != nil {
		client = ch.manager.Client()
	}
	ch.launchUIWork(func() {
		var apply func()
		var err error
		if client == nil {
			err = fmt.Errorf("会话服务未连接")
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			apply, err = work(ctx, client)
		}
		ch.onMain(func() {
			if ch.topicUI.epoch != epoch || ch.topicOwner() != owner {
				return
			}
			s.busy = false
			if err != nil {
				s.err = err.Error()
			} else if apply != nil {
				apply()
			}
			ch.invalidate()
		})
	})
}

func (ch *Chat) listTopics() {
	owner, root, id := ch.topicUI.owner, ch.projectRoot, ch.currentSessionID()
	var binding *teamConversation
	if ch.team != nil {
		copy := *ch.team
		binding = &copy
	}
	ch.topicOperation(func(ctx context.Context, client Client) (func(), error) {
		var res protocol.SessionTopicsResponse
		var err error
		if binding != nil {
			if ch.manager == nil {
				return nil, fmt.Errorf("Bot 会话服务未连接")
			}
			_, host, e := ch.manager.teamConnection(client)
			if e != nil {
				return nil, e
			}
			b := binding.binding
			res, err = host.ListTopics(ctx, b.Team, binding.actor, b.ID)
		} else if service, ok := client.(topicClient); ok {
			res, err = service.ListSessionTopics(ctx, protocol.SessionTopicsRequest{ProjectRoot: root, SessionID: id})
		} else {
			err = fmt.Errorf("会话服务不支持话题")
		}
		return func() {
			if ch.topicUI.owner == owner {
				ch.topicUI.topics = res.Topics
			}
		}, err
	})
}

func (ch *Chat) openTopics(fromTools bool) {
	s := &ch.topicUI
	s.owner, s.open, s.selected, s.confirm, s.err = ch.topicOwner(), true, "", false, ""
	s.toolsOrigin, s.toolsRefocus, s.detailOrigin = fromTools, false, false
	s.topics = nil
	ch.listTopics()
}

func (ch *Chat) createTopic() {
	s := &ch.topicUI
	name, text, root, id := strings.TrimSpace(s.name), s.text, ch.projectRoot, ch.currentSessionID()
	messageID := ch.messageMenu.id
	if name == "" || len([]rune(name)) > 100 || strings.ContainsAny(name, "\r\n") {
		s.err = "请输入不超过 100 个字的单行话题名称"
		return
	}
	var binding *teamConversation
	if ch.team != nil {
		copy := *ch.team
		binding = &copy
	}
	ch.topicOperation(func(ctx context.Context, client Client) (func(), error) {
		var err error
		if binding != nil {
			if ch.manager == nil {
				return nil, fmt.Errorf("Bot 会话服务未连接")
			}
			_, host, e := ch.manager.teamConnection(client)
			if e != nil {
				return nil, e
			}
			b := binding.binding
			_, err = host.CreateTopic(ctx, b.Team, binding.actor, b.ID, name, text)
		} else if service, ok := client.(topicClient); ok {
			_, err = service.CreateSessionTopic(ctx, protocol.CreateSessionTopicRequest{ProjectRoot: root, SessionID: id, Name: name, Text: text})
		} else {
			err = fmt.Errorf("会话服务不支持话题")
		}
		return func() {
			if ch.messageMenu.open && ch.messageMenu.id == messageID && s.create {
				s.create = false
				ch.messageMenu.open = false
				ch.messageMenu.refocus = ch.manager == nil || ch.manager.visible[ch]
			}
		}, err
	})
}

func (ch *Chat) deleteTopic() {
	s := &ch.topicUI
	topicID, root, id := s.selected, ch.projectRoot, ch.currentSessionID()
	var binding *teamConversation
	if ch.team != nil {
		copy := *ch.team
		binding = &copy
	}
	ch.topicOperation(func(ctx context.Context, client Client) (func(), error) {
		var err error
		if binding != nil {
			if ch.manager == nil {
				return nil, fmt.Errorf("Bot 会话服务未连接")
			}
			_, host, e := ch.manager.teamConnection(client)
			if e != nil {
				return nil, e
			}
			b := binding.binding
			err = host.DeleteTopic(ctx, b.Team, binding.actor, b.ID, topicID)
		} else if service, ok := client.(topicClient); ok {
			err = service.DeleteSessionTopic(ctx, protocol.DeleteSessionTopicRequest{ProjectRoot: root, SessionID: id, TopicID: topicID})
		} else {
			err = fmt.Errorf("会话服务不支持话题")
		}
		return func() {
			for i := range s.topics {
				if s.topics[i].ID == topicID {
					s.topics = append(s.topics[:i], s.topics[i+1:]...)
					break
				}
			}
			s.selected, s.confirm = "", false
		}, err
	})
}

func (ch *Chat) topicDialogs(c *ui.Context) {
	s := &ch.topicUI
	if s.owner != "" && s.owner != ch.topicOwner() {
		epoch, shareEpoch := s.epoch+1, s.shareEpoch+1
		*s = topicUIState{epoch: epoch, shareEpoch: shareEpoch}
		ch.messageMenu = messageMenuState{}
	}

	if s.share {
		ch.dialog(c, "message-share-dialog", &s.share, theme.BotMemoryDialogWidth, func() {
			ui.Text(c, "分享消息").FontSize(theme.FontTitle).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text)
			ui.Text(c, "消息预览").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
			ui.Column(c).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusInput).Background(ch.pal.Surface).Children(func() {
				author := "Sable"
				if s.mine {
					author = "用户"
				} else if ch.team != nil {
					author = ch.team.binding.Name
				}
				ui.Text(c, author).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text)
				group := ch.ActiveSessionGroup()
				project := "独立对话"
				if group != "" {
					project = filepath.Base(group)
				}
				ui.Text(c, project).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…")
				ui.Scroll(c.Key("message-share-body")).FillWidth().MaxHeight(theme.BotMemoryListHeight).Children(func() { ui.Text(c, s.text).FontSize(theme.FontBody).TextColor(ch.pal.Text).Wrap() })
			})
			ui.Text(c, "预览这条消息的分享样式。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
			if s.shareCopyStatus != "" {
				color := ch.pal.Success
				if s.shareCopyStatus != "已复制消息" {
					color = ch.pal.Danger
				}
				ui.Text(c, s.shareCopyStatus).FontSize(theme.FontCaption).TextColor(color).Wrap()
			}
			ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
				if textAction(c.Key("message-share-copy"), ch.pal, "复制预览消息", "复制消息", false, s.shareCopyPending, false, false).Clicked() {
					owner, epoch := s.owner, s.shareEpoch
					s.shareCopyPending, s.shareCopyStatus = true, ""
					c.WriteClipboardThen(s.text, func(err error) {
						if !s.share || s.owner != owner || s.shareEpoch != epoch {
							return
						}
						s.shareCopyPending = false
						if err != nil {
							s.shareCopyStatus = "复制失败，请重试。"
						} else {
							s.shareCopyStatus = "已复制消息"
						}
					})
				}
				if textAction(c.Key("message-share-done"), ch.pal, "完成分享预览", "完成", false, false, true, false).Clicked() {
					s.share = false
					ch.messageMenu.refocus = true
				}
			})
		})
		if !s.share {
			ch.messageMenu.refocus = true
		}
	}
	if !s.open {
		return
	}
	ch.dialog(c, "topics-dialog", &s.open, theme.BotMemoryDialogWidth, func() {
		var active *protocol.SessionTopic
		for i := range s.topics {
			if s.topics[i].ID == s.selected {
				active = &s.topics[i]
				break
			}
		}
		title := "会话话题"
		if active != nil {
			title = active.Name
		}
		ui.Text(c, title).FontSize(theme.FontTitle).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text).Wrap()
		if s.err != "" {
			ui.Text(c, s.err).FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
		}
		if active == nil {
			ui.Text(c, "把相关讨论聚在一起").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
			if s.busy {
				ui.Text(c, "正在加载话题…").FontSize(theme.FontSecondary).TextColor(ch.pal.Muted)
			} else if len(s.topics) == 0 && s.err == "" {
				ui.Text(c, "还没有话题。可以从消息操作中创建话题。").FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).Wrap()
			}
			ui.Scroll(c.Key("topic-list")).FillWidth().MaxHeight(theme.BotMemoryListHeight).Children(func() {
				ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
					for _, topic := range s.topics {
						topic := topic
						if ch.composerAddMenuRow(c, "打开话题 "+topic.Name, topic.Name, icons.FileText, s.busy).Clicked() {
							s.selected = topic.ID
							s.confirm = false
						}
					}
				})
			})
			ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
				if s.err != "" && textAction(c.Key("topic-retry"), ch.pal, "重试加载话题", "重试", false, s.busy, false, false).Clicked() {
					ch.listTopics()
				}
				if textAction(c.Key("topic-close"), ch.pal, "关闭话题", "完成", false, s.busy, true, false).Clicked() {
					s.open = false
				}
			})
			return
		}
		ui.Text(c, "会话话题").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
		ui.Box(c).FillWidth().Radius(theme.RadiusInput).Background(ch.pal.Surface).Padding(theme.Space3).Children(func() {
			ui.Scroll(c.Key("topic-text")).FillWidth().MaxHeight(theme.BotMemoryListHeight).Children(func() { ui.Text(c, active.Text).FontSize(theme.FontBody).TextColor(ch.pal.Text).Wrap() })
		})
		ui.Row(c).FillWidth().Children(func() {
			remove := textAction(c.Key("topic-delete"), ch.pal, "删除话题", "删除话题", false, s.busy, false, false)
			if s.deleteRefocus {
				remove.Focus()
				s.deleteRefocus = false
			}
			if remove.Clicked() {
				s.confirm, s.focus = true, true
			}
			components.Popover(c, remove, &s.confirm, components.PopoverOptions{Key: "topic-delete-confirmation", Width: theme.SidebarWidth, Label: "删除话题确认"}, func(panel ui.Element) {
				panel.AttachTo(remove, ui.AnchorBottomStart, ui.AnchorTopStart)
				ui.Text(c, "删除话题？原消息会保留。").FontSize(theme.FontSecondary).TextColor(ch.pal.Text).Wrap()
				ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
					cancel := textAction(c.Key("topic-delete-cancel"), ch.pal, "取消删除话题", "取消", false, s.busy, false, false)
					if s.focus {
						cancel.Focus()
						s.focus = false
					}
					if cancel.Clicked() {
						s.confirm = false
						s.deleteRefocus = true
					}
					if textAction(c.Key("topic-delete-confirm"), ch.pal, "确认删除话题", "删除", false, s.busy, true, false).Clicked() {
						ch.deleteTopic()
					}
				})
				if panel.OverlayShortcut(0, ui.KeyEscape) {
					s.confirm = false
					s.deleteRefocus = true
				}
			})
		})
		ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Wrap().Children(func() {
			if textAction(c.Key("topic-back"), ch.pal, "返回话题列表", "返回话题", false, s.busy || s.confirm, false, false).Clicked() {
				s.selected = ""
			}
			if textAction(c.Key("topic-reply"), ch.pal, "引用并继续", "引用并继续", false, s.busy || s.confirm || (ch.history.only && ch.history.loading), true, false).Clicked() {
				ch.composer.quote = active.Text
				if ch.history.only && ch.manager != nil {
					ch.manager.continueHistory(ch)
				}
				s.open = false
				ch.composerRefocus = true
			}
		})
	})
	if !s.open && s.confirm {
		s.open, s.confirm, s.deleteRefocus = true, false, true
	}
	if !s.open && s.toolsOrigin && !ch.composerRefocus {
		s.toolsRefocus = true
	}
	if !s.open && s.detailOrigin {
		s.detailOrigin = false
		if !ch.composerRefocus && ch.BotDetailsVisible() {
			ch.RefocusDetailEntry("detail-topics")
		}
	}
}
