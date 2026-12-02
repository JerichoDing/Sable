package chat

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/memory"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

// Each Chat owns its editor. Detail Back suspends a draft in its memory list;
// the standalone dialog retains its draft when closed. Discard is explicit.
type teamMemoryState struct {
	open, busy, editing, discard, loaded             bool
	inDetails, list, refocus                         bool
	scroll, listScroll                               ui.ScrollState
	files                                            []protocol.MemoryFile
	layer, name, content, original, rev, err, notice string
}

func (s *teamMemoryState) dirty() bool { return s.editing && (s.content != s.original || s.rev == "") }

func (ch *Chat) openTeamMemory() {
	s := &ch.team.memory
	s.open = true
	s.inDetails = ch.rightPanel == panelDetails
	if s.inDetails {
		ch.SetDetailContent(ch.teamMemoryDetail, func() { s.open, s.inDetails = false, false })
	}
	if !s.editing && !s.busy {
		ch.listTeamMemory()
	}
}

func (ch *Chat) TeamMemoryChanged(e protocol.Event) {
	if ch.team == nil || e.MemoryContext == nil {
		return
	}
	b, scope := ch.team.binding, e.MemoryContext.Scope
	if b.Team != scope.TeamID || b.Bot != scope.BotID || b.ID != scope.ContextID || b.ProjectRoot != e.MemoryContext.ProjectRoot {
		return
	}
	s := &ch.team.memory
	if s.editing && s.name == e.ResourceName && s.layer == e.ResourceScope && !s.busy {
		s.notice = "记忆已更新，草稿已保留；保存时会核对版本。"
	} else if s.open && !s.editing && !s.busy {
		ch.listTeamMemory()
	}
}

// Work captures the connection and binding before the goroutine. Completion
// never applies one connection's result to its replacement.
func (ch *Chat) memoryJob(work func(context.Context, *team.Host, team.Context, string) (func(), error)) {
	s := &ch.team.memory
	if s.busy {
		return
	}
	s.busy, s.err, s.notice = true, "", ""
	client, b, actor := ch.manager.Client(), ch.team.binding, ch.team.actor
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, host, err := ch.manager.teamConnection(client)
		var apply func()
		if err == nil {
			apply, err = work(ctx, host, b, actor)
		}
		ch.manager.dispatch(func() {
			s.busy = false
			if ch.manager.Client() != client {
				s.err = "连接已变化，草稿已保留；请重新读取或保存。"
			} else if err != nil {
				if memory.IsRevConflict(memory.Classify(err)) {
					s.err = "文件已更新或同名记忆已存在，草稿已保留。请先复制需要保留的内容，再返回列表读取最新版本后合并。"
				} else {
					s.err = err.Error()
				}
			} else if apply != nil {
				apply()
			}
			ch.manager.changed()
		})
	}()
}
func (ch *Chat) listTeamMemory() {
	ch.memoryJob(func(ctx context.Context, h *team.Host, b team.Context, actor string) (func(), error) {
		res, err := h.ListMemory(ctx, b.Team, actor, b.ID)
		return func() { ch.team.memory.files, ch.team.memory.loaded = res.Files, true }, err
	})
}
func (ch *Chat) readTeamMemory(file protocol.MemoryFile) {
	ch.memoryJob(func(ctx context.Context, h *team.Host, b team.Context, actor string) (func(), error) {
		res, err := h.ReadMemory(ctx, b.Team, actor, b.ID, file.Scope, file.Name, "")
		return func() {
			s := &ch.team.memory
			s.editing, s.discard = true, false
			s.layer, s.name, s.content, s.original, s.rev = file.Scope, file.Name, res.Content, res.Content, res.Rev
		}, err
	})
}
func (ch *Chat) saveTeamMemory() {
	draft := ch.team.memory
	ch.memoryJob(func(ctx context.Context, h *team.Host, b team.Context, actor string) (func(), error) {
		res, err := h.WriteMemory(ctx, b.Team, actor, b.ID, draft.layer, strings.TrimSpace(draft.name), draft.content, draft.rev)
		return func() {
			s := &ch.team.memory
			s.rev, s.original, s.name = res.Rev, draft.content, strings.TrimSpace(draft.name)
			s.notice = "已保存；下次运行加载最新记忆。"
			if res.Warn != "" {
				s.notice += " " + res.Warn
			}
		}, err
	})
}
func (ch *Chat) leaveTeamMemory() {
	s := &ch.team.memory
	if s.dirty() {
		s.discard = true
		return
	}
	s.editing = false
	ch.listTeamMemory()
}

// State matrix: native focus/hover/press; busy disables edits and mutations;
// dirty keeps drafts; conflict/error retains text; saved shows confirmation.
func (ch *Chat) teamMemoryDialog(c *ui.Context) {
	if ch.team == nil || !ch.team.memory.open || ch.team.memory.inDetails {
		return
	}
	s := &ch.team.memory
	actions := components.ModalActionsOptions{}
	if s.editing {
		actions.OnSave = ch.saveTeamMemory
		actions.SaveLabel = "保存 Bot 记忆"
		actions.SaveDisabled = s.busy || strings.TrimSpace(s.name) == "" || !s.dirty()
	}
	ch.dialog(c, "bot-memory-dialog", &s.open, theme.BotMemoryDialogWidth, func() {
		root := ui.Column(c).FillWidth().Gap(theme.Space3)
		root.Children(func() { ch.teamMemoryContent(c) })
		if s.discard && root.OverlayShortcut(0, ui.KeyEscape) {
			s.discard = false
		}
	}, actions)
}

func (ch *Chat) closeTeamMemory() {
	s := &ch.team.memory
	if s.inDetails {
		ch.ClearDetailContent()
		key := "detail-memory"
		if ch.botSettingsOpen {
			key = "bot-settings-memory"
		}
		ch.RefocusDetailEntry(key)
	}
	s.open, s.inDetails = false, false
}

func (ch *Chat) backTeamMemoryDetail() {
	s := &ch.team.memory
	if s.busy {
		return
	}
	switch {
	case s.discard:
		s.discard = false
	case s.editing && !s.list:
		s.list = true
		s.refocus = true
	default:
		ch.closeTeamMemory()
	}
}

func (ch *Chat) teamMemoryDetail(c *ui.Context) {
	s := &ch.team.memory
	back := "返回 Bot 详情"
	if s.editing && !s.list {
		back = "返回 Bot 记忆列表"
	}
	scroll := &s.listScroll
	if s.editing && !s.list {
		scroll = &s.scroll
	}
	ch.detailSubpage(c, "bot-memory-page", back, func() {
		ui.Scroll(c.Key("memory-body")).Scrollbars(false).TrackScroll(scroll).Fill().MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(theme.Space3).Gap(theme.Space3).Children(func() { ch.teamMemoryContent(c) })
		})
	}, ch.backTeamMemoryDetail)
}

func (ch *Chat) teamMemoryContent(c *ui.Context) {
	s := &ch.team.memory
	ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
		ch.avatarView(c, whale.Options{Size: theme.BotAvatarSize, State: ch.whaleState(), Live: true, Pet: !s.busy, Label: "记忆所属 Bot 形象"})
		ui.Text(c, ch.team.binding.Name+" · 专属记忆").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
	})
	ui.Text(c, "画像与项目记忆都属于当前 Bot 会话，不与普通会话或其他 Bot 共享。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
	if s.err != "" {
		ui.Text(c, s.err).Label("Bot 记忆错误").FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
	}
	if s.dirty() {
		ui.Text(c, "当前有未保存的修改。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
	}
	if s.notice != "" && !(s.dirty() && strings.HasPrefix(s.notice, "已保存")) {
		ui.Text(c, s.notice).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
	}
	if s.editing && (!s.inDetails || !s.list) {
		if s.rev == "" {
			ui.TextInput(c, &s.name).Label("Bot 记忆文件名").Placeholder("topic.md").FillWidth().Disabled(s.busy)
		} else {
			ui.Text(c, s.name).FontSize(theme.FontSecondary).TextColor(ch.pal.Text)
		}
		layer := "项目记忆"
		if s.layer == "global" {
			layer = "画像记忆"
		}
		ui.Text(c, layer).FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
		ui.TextArea(c, &s.content).Label("Bot 记忆正文").FillWidth().Lines(6, 8).Disabled(s.busy)
		if s.discard {
			ui.Text(c, "尚有未保存的修改。保存后返回，或明确放弃草稿。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
			ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
				if textAction(c.Key("memory-discard"), ch.pal, "放弃 Bot 记忆草稿", "放弃草稿", false, s.busy, false, false).Clicked() {
					s.editing, s.discard = false, false
					ch.listTeamMemory()
				}
				if textAction(c.Key("memory-continue"), ch.pal, "继续编辑 Bot 记忆", "继续编辑", false, false, false, false).Clicked() {
					s.discard = false
				}
			})
		}
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
			if !s.inDetails && textAction(c.Key("memory-back"), ch.pal, "返回 Bot 记忆列表", "返回列表", false, s.busy, false, false).Clicked() {
				ch.leaveTeamMemory()
			}
			if s.inDetails && textAction(c.Key("memory-save"), ch.pal, "保存 Bot 记忆", "保存", false, s.busy || strings.TrimSpace(s.name) == "" || !s.dirty(), true, false).Clicked() {
				ch.saveTeamMemory()
			}
		})
	} else {
		if s.editing {
			resume := textAction(c.Key("memory-resume"), ch.pal, "继续编辑 Bot 记忆", "继续编辑记忆", false, s.busy, false, false)
			if s.refocus {
				resume.Focus().ScrollIntoView()
				s.refocus = false
			}
			if resume.Clicked() {
				s.list = false
			}
			if textAction(c.Key("memory-discard-draft"), ch.pal, "放弃 Bot 记忆草稿", "放弃未保存草稿", false, s.busy, false, false).Clicked() {
				s.editing, s.list = false, false
			}
		}
		ui.Scroll(c.Key("bot-memory-files")).Scrollbars(false).FillWidth().MaxHeight(theme.BotMemoryListHeight).Children(func() {
			ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
				if !s.loaded {
					message := "无法读取记忆，请刷新重试。"
					if s.busy {
						message = "正在读取记忆…"
					}
					ui.Text(c, message).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).Wrap()
				} else if len(s.files) == 0 {
					ui.Text(c, "暂无记忆").FontSize(theme.FontSecondary).TextColor(ch.pal.Muted)
				}
				for _, file := range s.files {
					layer := "项目"
					if file.Scope == "global" {
						layer = "画像"
					}
					if textAction(c.Key(file.Scope+"/"+file.Name), ch.pal, "读取 Bot 记忆 "+file.Scope+"/"+file.Name, layer+" · "+file.Name, false, s.busy || s.editing, false, true).Clicked() {
						ch.readTeamMemory(file)
					}
				}
			})
		})
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
			for _, layer := range []string{"global", "project"} {
				label := "新建项目记忆"
				if layer == "global" {
					label = "新建画像记忆"
				}
				if textAction(c.Key("new-"+layer), ch.pal, label, label, false, s.busy || !s.loaded || s.editing, false, false).Clicked() {
					s.editing, s.discard = true, false
					s.list = false
					s.layer, s.name, s.content, s.original, s.rev = layer, "", "", "", ""
					s.err, s.notice = "", ""
				}
			}
			if ch.iconAction(c, "memory-refresh", "刷新 Bot 记忆", icons.Refresh, false, s.busy).Clicked() {
				ch.listTeamMemory()
			}
		})
	}
	if s.inDetails && textAction(c.Key("memory-close"), ch.pal, "关闭 Bot 记忆", "关闭", false, false, false, false).Clicked() {
		ch.closeTeamMemory()
	}
}
