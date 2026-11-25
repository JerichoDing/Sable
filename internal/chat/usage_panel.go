package chat

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	bizcomponents "mygo-pilot/internal/business/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

// UsagePanel reads evidence from its originating Context. It does not make
// model requests or calculate a misleading total over a partially loaded page.
type UsagePanel struct {
	ch                    *Chat
	binding               team.Context
	actor                 string
	side, loading, closed bool
	before                int64
	previous              []int64
	runs                  []team.RunUsage
	questions             []team.SideQuestion
	err                   string
	scroll                ui.ScrollState
	insightPage           int
	launch                func(func() func())
}

func (ch *Chat) CanUsage() bool { return ch.team != nil && ch.manager != nil }
func (ch *Chat) NewUsagePanel() *UsagePanel {
	if !ch.CanUsage() {
		return nil
	}
	p := &UsagePanel{ch: ch, binding: ch.team.binding, actor: ch.team.actor}
	p.refresh()
	return p
}
func (p *UsagePanel) Close() { p.closed = true }
func (p *UsagePanel) refresh() {
	p.load(p.side, p.before, p.previous)
}

// Keep the last committed page and cursor until the requested page succeeds.
func (p *UsagePanel) load(side bool, before int64, previous []int64) {
	if p.loading || p.closed {
		return
	}
	p.loading = true
	p.err = ""
	client := p.ch.manager.Client()
	previous = append([]int64(nil), previous...)
	task := func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s, _, err := p.ch.manager.teamConnection(client)
		var runs []team.RunUsage
		var questions []team.SideQuestion
		if err == nil {
			if side {
				questions, err = s.SideUsagePage(ctx, p.binding.Team, p.actor, p.binding.ID, before, 50)
			} else {
				runs, err = s.RunUsagePage(ctx, p.binding.Team, p.actor, p.binding.ID, before, 50)
			}
		}
		return func() {
			p.loading = false
			if p.closed {
				return
			}
			if p.ch.manager.Client() != client {
				p.err = "连接已变化，请重新读取用量记录。"
			} else if err != nil {
				p.err = err.Error()
			} else {
				p.side, p.before, p.previous = side, before, previous
				p.runs, p.questions = runs, questions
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
func (p *UsagePanel) selectSource(side bool) {
	if p.loading || p.side == side {
		return
	}
	p.load(side, 0, nil)
}
func (p *UsagePanel) older() {
	if p.loading {
		return
	}
	var next int64
	if p.side {
		if len(p.questions) < 50 {
			return
		}
		next = p.questions[len(p.questions)-1].Sequence
	} else {
		if len(p.runs) < 50 {
			return
		}
		next = p.runs[len(p.runs)-1].Sequence
	}
	previous := append(append([]int64(nil), p.previous...), p.before)
	p.load(p.side, next, previous)
}
func (p *UsagePanel) newer() {
	if p.loading || len(p.previous) == 0 {
		return
	}
	before := p.previous[len(p.previous)-1]
	p.load(p.side, before, p.previous[:len(p.previous)-1])
}

func usageText(u protocol.UsageEvidence) string {
	if u.Status != "sdk" {
		return "用量未知（SDK 未提供可确认的统计）"
	}
	return fmt.Sprintf("SDK token：输入 %d · 输出 %d · 缓存读取 %d · 缓存写入 %d · 总计 %d", u.Input, u.Output, u.CacheRead, u.CacheWrite, u.TotalTokens)
}
func usageState(state string) string {
	if s, ok := map[string]string{"running": "运行中", "accepted": "已接受", "queued": "等待执行", "succeeded": "已完成", "done": "已完成", "failed": "失败", "cancelled": "已停止", "interrupted": "已中断", "needs_attention": "待确认", "answering": "回答中"}[state]; ok {
		return s
	}
	return state
}
func usageSourceButton(c *ui.Context, title, label string, selected, disabled bool) ui.Element {
	return textAction(c, theme.PaletteFor(c.Theme()), label, title, selected, disabled, false, false).Checked(selected)
}
func usageLine(c *ui.Context, text string) {
	pal := theme.PaletteFor(c.Theme())
	ui.Text(c, text).FontSize(theme.FontCaption).TextColor(pal.Muted).Wrap()
}
func usageDetail(c *ui.Context, u protocol.UsageEvidence) {
	model := u.Model
	if model == "" {
		model = "模型未知"
	}
	if u.ResponseModel != "" {
		model += " → " + u.ResponseModel
	}
	usageLine(c, model)
	usageLine(c, usageText(u))
	// Even a nonzero SDK estimate may use a stale/default price. Keep it as raw
	// evidence in storage, never present it as an invoice or a hard budget.
	usageLine(c, "费用未知：尚未核对模型价格和实际账单")
}

// State matrix: native hover/press/focus; source selection is explicit; loading
// disables paging; empty/unknown/partial/error never become a zero total.
func (p *UsagePanel) View(c *ui.Context) {
	pal := theme.PaletteFor(c.Theme())
	ui.Column(c).Fill().Padding(theme.Space3).Gap(theme.Space2).Label("用量与能力面板").Children(func() {
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			name := p.binding.Name
			if p.ch != nil && p.ch.team != nil && p.ch.team.binding.Team == p.binding.Team && p.ch.team.binding.ID == p.binding.ID && p.ch.team.binding.Bot == p.binding.Bot {
				name = p.ch.team.binding.Name
				p.ch.avatarView(c, whale.Options{Size: theme.BotAvatarSize, State: p.ch.whaleState(), Live: true, Pet: !p.loading, Label: "用量所属 Bot 形象"})
			}
			titleText := name + " · 用量与能力"
			ui.Text(c, titleText).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(titleText)
		})
		usageLine(c, "按实际请求记录；SDK 统计不等于账单。缺失记录和费用显示未知，不提供预算硬限额。")
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
			if usageSourceButton(c, "主任务", "查看主任务用量", !p.side, p.loading).Clicked() {
				p.selectSource(false)
			}
			if usageSourceButton(c, "侧边问答", "查看侧边问答用量", p.side, p.loading).Clicked() {
				p.selectSource(true)
			}
			if iconActionWithPalette(c, pal, "usage-refresh", "刷新用量记录", icons.Refresh, false, p.loading, pal.Card).Clicked() {
				p.refresh()
			}
		})
		if p.err != "" {
			message := p.err
			if len(p.runs) > 0 || len(p.questions) > 0 {
				message = "读取失败，保留上次读取的记录：" + message
			}
			ui.Text(c, message).Label("用量读取错误").FontSize(theme.FontCaption).TextColor(pal.Danger).Wrap()
		}
		if p.loading {
			bizcomponents.Loading(c, bizcomponents.LoadingProps{
				Model: bizcomponents.LoadingModel{Key: "usage-panel-loading", Mode: bizcomponents.LoadingModeDrive, Status: bizcomponents.LoadingStatusRunning, Label: "正在读取…"},
				Sound: p.ch.Sound,
			})
		}
		// 仅展示当前已加载分页的真实条数，绝不计算误导性的跨页总额。
		if !p.loading && (len(p.runs) > 0 || len(p.questions) > 0) {
			pageKind := "本页主任务"
			count := len(p.runs)
			if p.side {
				pageKind = "本页侧边问答"
				count = len(p.questions)
			}
			bizcomponents.Insight(c, bizcomponents.InsightProps{
				Model: bizcomponents.InsightModel{
					Key:    "usage-page-insight",
					Header: "当前分页证据",
					Cards: []bizcomponents.InsightCard{
						{
							ID:      "page-count",
							Title:   pageKind,
							Metric:  fmt.Sprintf("%d 条", count),
							Summary: "仅反映当前页记录数，不作为全量总计或账单估算",
						},
					},
				},
				PageIndex: &p.insightPage,
				Sound:     p.ch.Sound,
			})
		}
		ui.Scroll(c.Key("usage-records")).TrackScroll(&p.scroll).FillWidth().Grow(1).MinHeight(0).Gap(theme.Space3).Children(func() {
			if p.side {
				if len(p.questions) == 0 && !p.loading && p.err == "" {
					usageLine(c, "当前页没有侧边问答记录。")
				}
				for _, q := range p.questions {
					ui.Column(c.Key(q.ID)).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).Background(pal.Card).Border(theme.BorderHairline, pal.Hairline).Children(func() {
						ui.Text(c, q.Question).FontSize(theme.FontBody).TextColor(pal.Text).Wrap()
						usageLine(c, usageState(q.State)+" · "+q.ID)
						usageLine(c, "工具：无；独立零工具请求")
						if q.Result == nil || len(q.Result.Attempts) == 0 {
							usageLine(c, "用量与费用未知：未收到完整调用统计")
						} else {
							for i, u := range q.Result.Attempts {
								usageLine(c, fmt.Sprintf("调用 %d", i+1))
								usageDetail(c, u)
							}
						}
					})
				}
			} else {
				if len(p.runs) == 0 && !p.loading && p.err == "" {
					usageLine(c, "当前页没有主任务记录。")
				}
				for _, r := range p.runs {
					ui.Column(c.Key(r.Run)).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).Background(pal.Card).Border(theme.BorderHairline, pal.Hairline).Children(func() {
						ui.Text(c, usageState(r.State)+" · "+r.Run).FontSize(theme.FontBody).TextColor(pal.Text).Wrap()
						if r.Automation != nil {
							usageLine(c, fmt.Sprintf("自动化授权：工具 [%s]；Shell %t；目录 [%s]", strings.Join(r.Automation.Tools, ", "), r.Automation.Shell, strings.Join(r.Automation.Roots, ", ")))
						}
						if r.Execution == nil {
							usageLine(c, "用量与能力未知：尚无完整执行回执（可能为旧记录或运行中断）")
							return
						}
						if caps := r.Execution.Capabilities; caps != nil {
							if caps.BotRevision > 0 {
								refs := make([]string, 0, len(caps.Assigned))
								for _, ref := range caps.Assigned {
									refs = append(refs, fmt.Sprintf("%s %s · 修订 %d", ref.Kind, ref.Name, ref.Revision))
								}
								selection := strings.Join(refs, "；")
								if selection == "" {
									selection = "无"
								}
								usageLine(c, fmt.Sprintf("Bot 修订 %d · 已分配能力：%s", caps.BotRevision, selection))
							}
							mode := "交互模式"
							if caps.ReadOnly {
								mode = "只读模式"
							}
							usageLine(c, mode+" · 接受时已注册工具（仍受权限控制）："+strings.Join(caps.AdvertisedTools, ", "))
						} else {
							usageLine(c, "接受时工具配置未知")
						}
						count := 0
						for _, m := range r.Execution.Messages {
							if m.Role == "assistant" && m.Usage == nil {
								usageLine(c, "SDK 消息 "+m.EntryID+"：用量与费用未知（旧回执未包含统计）")
							}
							if m.Usage != nil {
								count++
								usageLine(c, "SDK 消息 "+m.EntryID)
								usageDetail(c, *m.Usage)
							}
							if m.Tool != nil {
								state := "返回成功"
								if m.Tool.IsError {
									state = "返回错误或被拒绝"
								}
								usageLine(c, "工具结果："+m.Tool.Name+" · "+state+" · "+m.Tool.CallID)
							}
						}
						if count == 0 {
							usageLine(c, "用量与费用未知：未收到助手消息统计")
						}
					})
				}
			}
		})
		ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
			if textAction(c.Key("usage-newer"), pal, "较新用量记录", "较新记录", false, p.loading || len(p.previous) == 0, false, false).Clicked() {
				p.newer()
			}
			more := len(p.runs) == 50
			if p.side {
				more = len(p.questions) == 50
			}
			if textAction(c.Key("usage-older"), pal, "较早用量记录", "较早记录", false, p.loading || !more, false, false).Clicked() {
				p.older()
			}
		})
	})
}
