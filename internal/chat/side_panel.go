package chat

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	bizcomponents "mygo-pilot/internal/business/components"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

// SidePanel belongs to one originating Bot Chat. Hiding the workspace keeps
// its draft; closing this tab stops only its side question and retains history.
type SidePanel struct {
	ch                                            *Chat
	binding                                       team.Context
	actor                                         string
	chats                                         []team.SideChat
	selected                                      team.SideChat
	entries                                       []team.SideQuestion
	draft, err, requestID, requestText            string
	drafts                                        map[string]string
	md                                            map[string]*markdown.Options
	loading, answering, stopping, listing, closed bool
	launch                                        func(func() func()) // Deterministic UI job seam; production uses Manager.
	sendCancel                                    context.CancelFunc
}

func (ch *Chat) CanSideQuestions() bool {
	return ch.team != nil && ch.team.binding.Kind == "direct" && ch.team.binding.AutomationTask == "" && ch.manager != nil
}
func (ch *Chat) NewSidePanel() *SidePanel {
	if !ch.CanSideQuestions() {
		return nil
	}
	p := ch.newSidePanel()
	p.refresh()
	return p
}

// NewSidePanelForNewChat is the details menu's new-chat action. The history
// entry continues to use NewSidePanel, so existing conversations remain visible.
func (ch *Chat) NewSidePanelForNewChat() *SidePanel {
	if !ch.CanSideQuestions() {
		return nil
	}
	p := ch.newSidePanel()
	p.create()
	return p
}

func (ch *Chat) newSidePanel() *SidePanel {
	return &SidePanel{ch: ch, binding: ch.team.binding, actor: ch.team.actor, drafts: make(map[string]string), md: make(map[string]*markdown.Options), listing: true}
}
func (p *SidePanel) Title() string {
	if p.selected.ID != "" {
		return p.selected.Title
	}
	return "侧边问答"
}
func (p *SidePanel) Close() {
	if p == nil || p.closed {
		return
	}
	p.stop()
	p.closed = true
}

func (p *SidePanel) job(timeout time.Duration, work func(context.Context, *team.Store, *team.Host) (func(), error), finish func()) {
	client := p.ch.manager.Client()
	task := func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		store, host, err := p.ch.manager.teamConnection(client)
		var apply func()
		if err == nil {
			apply, err = work(ctx, store, host)
		}
		return func() {
			finish()
			if p.closed {
				return
			}
			if p.ch.manager.Client() != client {
				p.err = "连接已变化，请刷新记录；草稿已保留。"
			} else if errors.Is(err, context.Canceled) {
				p.err = "已停止，提问草稿已保留。"
			} else if err != nil {
				p.err = err.Error()
			} else if apply != nil {
				apply()
			}
			p.ch.manager.changed()
		}
	}
	if p.launch != nil {
		p.launch(task)
	} else {
		go func() { apply := task(); p.ch.manager.dispatch(apply) }()
	}
}
func (p *SidePanel) refresh() {
	if p.loading || p.answering || p.stopping || p.closed {
		return
	}
	p.loading, p.err = true, ""
	selected := p.selected.ID
	p.job(30*time.Second, func(ctx context.Context, s *team.Store, _ *team.Host) (func(), error) {
		chats, err := s.SideChats(ctx, p.binding.Team, p.actor, p.binding.ID)
		if err != nil {
			return nil, err
		}
		var entries []team.SideQuestion
		if selected != "" {
			entries, err = s.SideQuestions(ctx, p.binding.Team, p.actor, p.binding.ID, selected)
		}
		return func() {
			p.chats = chats
			p.entries = entries
			for _, c := range chats {
				if c.ID == selected {
					p.selected = c
				}
			}
		}, err
	}, func() { p.loading = false })
}
func (p *SidePanel) create() {
	if p.loading || p.answering || p.stopping {
		return
	}
	p.loading, p.err = true, ""
	id := newRunID()
	p.job(30*time.Second, func(ctx context.Context, s *team.Store, _ *team.Host) (func(), error) {
		chat, err := s.CreateSideChat(ctx, p.binding.Team, p.actor, p.binding.ID, id)
		return func() {
			p.drafts[p.selected.ID] = p.draft
			p.selected = chat
			p.entries = nil
			p.draft = ""
			p.requestID = ""
			p.listing = false
		}, err
	}, func() { p.loading = false })
}
func (p *SidePanel) selectChat(chat team.SideChat) {
	if p.loading || p.answering || p.stopping {
		return
	}
	p.drafts[p.selected.ID] = p.draft
	p.selected = chat
	p.draft = p.drafts[chat.ID]
	p.entries = nil
	p.listing = false
	p.requestID = ""
	p.refresh()
}
func (p *SidePanel) activeQuestion() string {
	if p.answering {
		return p.requestID
	}
	for _, q := range p.entries {
		if q.State == "answering" {
			return q.ID
		}
	}
	return ""
}
func (p *SidePanel) send() {
	if p.loading || p.answering || p.stopping || p.selected.Closed || p.selected.ID == "" || strings.TrimSpace(p.draft) == "" || p.activeQuestion() != "" {
		return
	}
	p.answering, p.err = true, ""
	if p.requestID == "" || p.requestText != p.draft {
		p.requestID = newRunID()
		p.requestText = p.draft
	}
	id, text, chatID := p.requestID, p.draft, p.selected.ID
	callCtx, callCancel := context.WithTimeout(context.Background(), 135*time.Second)
	p.sendCancel = callCancel
	p.job(135*time.Second, func(ctx context.Context, s *team.Store, h *team.Host) (func(), error) {
		defer callCancel()
		q, err := h.SendSideQuestion(callCtx, p.binding.Team, p.actor, p.binding.ID, chatID, id, text)
		if err != nil {
			return nil, err
		}
		entries, err := s.SideQuestions(ctx, p.binding.Team, p.actor, p.binding.ID, chatID)
		chats, chatErr := s.SideChats(ctx, p.binding.Team, p.actor, p.binding.ID)
		if err == nil {
			err = chatErr
		}
		return func() {
			p.entries = entries
			p.chats = chats
			for _, c := range chats {
				if c.ID == chatID {
					p.selected = c
				}
			}
			if q.State != "answering" {
				p.requestID = ""
			}
			if q.State == "done" {
				p.draft = ""
				p.drafts[chatID] = ""
			}
		}, err
	}, func() { p.answering = false; p.sendCancel = nil; callCancel() })
}
func (p *SidePanel) stop() {
	id := p.activeQuestion()
	if id == "" || p.stopping {
		return
	}
	p.stopping = true
	chatID := p.selected.ID
	stopLocal := p.sendCancel
	p.job(15*time.Second, func(ctx context.Context, s *team.Store, h *team.Host) (func(), error) {
		if stopLocal != nil {
			defer stopLocal()
		}
		if err := h.CancelSideQuestion(ctx, p.binding.Team, p.actor, p.binding.ID, id); err != nil {
			if stopLocal != nil && errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			return nil, err
		}
		entries, err := s.SideQuestions(ctx, p.binding.Team, p.actor, p.binding.ID, chatID)
		return func() { p.entries = entries }, err
	}, func() {
		p.stopping = false
		if stopLocal != nil {
			stopLocal()
		}
	})
}
func (p *SidePanel) archive(closed bool) {
	if p.loading || p.answering || p.stopping {
		return
	}
	p.loading, p.err = true, ""
	id := p.selected.ID
	p.job(30*time.Second, func(ctx context.Context, _ *team.Store, h *team.Host) (func(), error) {
		err := h.SetSideChatClosed(ctx, p.binding.Team, p.actor, p.binding.ID, id, closed)
		return func() { p.selected.Closed = closed }, err
	}, func() { p.loading = false })
}

// State matrix: native hover/press/focus; selection is source-bound; busy
// prevents duplicate sends, Stop stays independent; errors retain drafts.
func (p *SidePanel) View(c *ui.Context) {
	pal := theme.PaletteFor(c.Theme())
	root := ui.Column(c).Fill().Padding(theme.Space3).Gap(theme.Space2).Label("侧边问答面板")
	root.Children(func() {
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			name := p.binding.Name
			if p.ch != nil && p.ch.team != nil && p.ch.team.binding.Team == p.binding.Team && p.ch.team.binding.ID == p.binding.ID && p.ch.team.binding.Bot == p.binding.Bot {
				name = p.ch.team.binding.Name
				state := p.ch.whaleState()
				if !p.ch.AwaitingUser() && p.activeQuestion() != "" {
					state = whale.Thinking
					if p.stopping {
						state = whale.Waiting
					}
				}
				p.ch.avatarView(c, whale.Options{Size: theme.BotAvatarSize, State: state, Live: true, Pet: !p.loading && !p.answering && !p.stopping, Label: "侧边问答所属 Bot 形象"})
			}
			titleText := name + " · 侧边问答"
			ui.Text(c, titleText).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(titleText)
		})
		ui.Text(c, "只根据当前聊天进展回答，不执行工具，也不向主聊天发送消息。").FontSize(theme.FontCaption).TextColor(pal.Muted).Wrap()
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
			if iconActionWithPalette(c, pal, "side-history", "侧边问答历史", icons.Clock, p.listing, p.loading || p.answering || p.stopping, pal.Card).Clicked() {
				p.listing = !p.listing
				p.refresh()
			}
			if iconActionWithPalette(c, pal, "side-new", "新建侧边问答", icons.Plus, false, p.loading || p.answering || p.stopping, pal.Card).Clicked() {
				p.create()
			}
			if iconActionWithPalette(c, pal, "side-refresh", "刷新侧边问答", icons.Refresh, false, p.loading || p.answering || p.stopping, pal.Card).Clicked() {
				p.refresh()
			}
		})
		if p.err != "" {
			ui.Text(c, p.err).Label("侧边问答错误").FontSize(theme.FontCaption).TextColor(pal.Danger).Wrap()
		}
		if p.loading {
			bizcomponents.Loading(c, bizcomponents.LoadingProps{
				Model: bizcomponents.LoadingModel{Key: "side-loading", Mode: bizcomponents.LoadingModeDrive, Status: bizcomponents.LoadingStatusRunning, Label: "正在读取…"},
				Sound: p.ch.Sound,
			})
		}
		if p.listing || p.selected.ID == "" {
			ui.Scroll(c.Key("side-chat-list")).FillWidth().Grow(1).MinHeight(0).Gap(theme.Space2).Children(func() {
				if len(p.chats) == 0 && !p.loading && p.err == "" {
					ui.Text(c, "暂无问答，点击新建开始。").FontSize(theme.FontBody).TextColor(pal.Muted).Wrap()
				}
				for _, chat := range p.chats {
					title := chat.Title
					if chat.Closed {
						title += " · 已归档"
					}
					if textAction(c.Key(chat.ID), pal, "打开侧边问答 "+chat.ID, title, false, p.loading, false, true).Clicked() {
						p.selectChat(chat)
					}
				}
			})
			return
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
			ui.Text(c, p.selected.Title).FontSize(theme.FontSecondary).TextColor(pal.Text).SingleLine().Ellipsis("…").Tooltip(p.selected.Title).Grow(1).MinWidth(0)
			label := "归档"
			if p.selected.Closed {
				label = "重新打开"
			}
			if textAction(c.Key("side-archive"), pal, "归档或打开侧边问答", label, false, p.loading || p.answering || p.stopping, false, false).Clicked() {
				p.archive(!p.selected.Closed)
			}
		})
		ui.Scroll(c.Key("side-question-history")).FillWidth().Grow(1).MinHeight(0).Gap(theme.Space3).Children(func() {
			if len(p.entries) == 0 && !p.loading && p.err == "" {
				ui.Text(c, "可以询问已完成的工作、当前进度或已有结论。").FontSize(theme.FontBody).TextColor(pal.Muted).Wrap()
			}
			for _, q := range p.entries {
				ui.Column(c.Key(q.ID)).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).Background(pal.Card).Border(theme.BorderHairline, pal.Hairline).Children(func() {
					ui.Text(c, q.Question).FontSize(theme.FontBody).TextColor(pal.Text).Wrap()
					status := map[string]string{"answering": "正在回答", "done": "已回答", "failed": "回答失败", "cancelled": "已停止", "interrupted": "已中断，未自动重发"}[q.State]
					statusColor := pal.Muted
					switch q.State {
					case "failed":
						statusColor = pal.Danger
					case "cancelled", "interrupted":
						statusColor = pal.Warning
					}
					ui.Text(c, status).FontSize(theme.FontCaption).TextColor(statusColor)
					if q.Result != nil && q.Result.Answer != "" {
						opts := p.md[q.ID]
						if opts == nil {
							opts = &markdown.Options{}
							p.md[q.ID] = opts
						}
						opts.Theme = p.ch.markdownTheme(pal)
						st := bizcomponents.StreamingStatusDone
						switch q.State {
						case "answering":
							st = bizcomponents.StreamingStatusStreaming
						case "failed":
							st = bizcomponents.StreamingStatusError
						case "cancelled", "interrupted":
							st = bizcomponents.StreamingStatusCancelled
						}
						bizcomponents.Streaming(c, bizcomponents.StreamingProps{
							Model: bizcomponents.StreamingModel{
								Key:      "side-stream-" + q.ID,
								Status:   st,
								Text:     q.Result.Answer,
								ShowCopy: q.State == "done",
							},
							BodySlot: func() {
								if q.State == "answering" {
									markdown.Stream(c, q.Result.Answer, opts)
								} else {
									markdown.View(c, q.Result.Answer, opts)
								}
							},
							Sound: p.ch.Sound,
						})
					}
					if q.Error != "" {
						ui.Text(c, q.Error).FontSize(theme.FontCaption).TextColor(pal.Danger).Wrap()
					}
					if q.Result != nil && q.Result.Snapshot != nil {
						snap := q.Result.Snapshot
						note := fmt.Sprintf("基于 %s 的聊天快照", time.UnixMilli(snap.CapturedAt).Local().Format("01-02 15:04"))
						if snap.Truncated || snap.HistoryTruncated {
							note += "；较早内容已裁剪"
						}
						ui.Text(c, note).FontSize(theme.FontCaption).TextColor(pal.Muted).Wrap()
					}
				})
			}
			if p.answering {
				bizcomponents.Loading(c, bizcomponents.LoadingProps{
					Model: bizcomponents.LoadingModel{Key: "side-answering", Mode: bizcomponents.LoadingModeDrive, Status: bizcomponents.LoadingStatusRunning, Label: "正在回答当前问题…"},
					Sound: p.ch.Sound,
				})
			}
		})
		area := ui.TextArea(c.Key("side-input"), &p.draft).Label("侧边问答输入").Placeholder("询问当前进展…").FillWidth().Lines(2, 4).Disabled(p.loading || p.answering || p.stopping || p.selected.Closed)
		components.ProtectIMEEscape(area)
		ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
			if p.activeQuestion() != "" {
				if textAction(c.Key("side-stop"), pal, "停止侧边问答", "停止回答", false, p.stopping, false, false).Clicked() {
					p.stop()
				}
			} else if textAction(c.Key("side-send"), pal, "发送侧边问答", "提问", false, p.loading || p.stopping || p.selected.Closed || strings.TrimSpace(p.draft) == "", true, false).Clicked() {
				p.send()
			}
		})
	})
	// A side-pane shortcut belongs to its focused subtree, never the main composer.
	if root.FocusWithin() && root.OverlayShortcut(ui.Cmd, ui.KeyEnter) {
		p.send()
	}
}
