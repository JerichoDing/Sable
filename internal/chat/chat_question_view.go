// AskUser 提问横幅（PP-02 Task 4）：question-request 挂起时叠加的
// 结构化选择 Modal，与 permissionModal 同族视觉（Modal + Bg 卡 +
// Surface 选项 + PrimaryButton 提交）。多题逐题渲染；单选互斥、
// 多选可叠加；未选满提交禁用。
//
// 状态矩阵（选项行）：default/hover(Hover 垫)/selected(Press 垫 +
// Accent 文字)/disabled(无)；提交按钮：default(Accent)/disabled
// （Faint，未选满）；提交即关闭；取消入口停止当前回合并显示取消气泡。
package chat

import (
	"github.com/egoist/mygo/ui"

	bizcomponents "mygo-pilot/internal/business/components"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

// toggleOption 切换一个选项（单选互斥）。
func (ch *Chat) toggleOption(qi int, label string, multi bool) {
	ch.qsel.ToggleOption(qi, label, multi)
}

// allAnswered 每题至少一个选择。
func (ch *Chat) allAnswered(qs []protocol.Question) bool {
	return ch.qsel.AllAnswered(qs)
}

// questionModal 渲染 AskUser 提问（挂起时叠加）。
func (ch *Chat) questionModal(c *ui.Context) {
	if ch.question == nil {
		return
	}
	q := ch.question
	open := true
	_, height := c.Size()
	ch.dialog(c, "question-dialog", &open, 560, func() {
		ready := ch.allAnswered(q.questions)
		bizcomponents.Approval(c, bizcomponents.ApprovalProps{
			Model: bizcomponents.ApprovalModel{
				Key:              "question-approval-card",
				Kind:             bizcomponents.ApprovalKindQuestion,
				Badge:            "需要确认",
				Title:            "Agent 提问",
				ConfirmLabel:     "提交",
				ConfirmAriaLabel: "question-submit",
				RejectLabel:      "停止并取消",
				RejectAriaLabel:  "question-cancel",
				CanConfirm:       ready,
			},
			BodySlot: func() {
				// 内容区独立滚动，提交/取消操作始终留在弹窗底部。
				ui.Scroll(c.Key("question-body")).Label("question-body").MaxHeight(height - 10*theme.Space5 - theme.ControlHeightPill).FillWidth().Children(func() {
					ui.Column(c).Gap(theme.Space3).FillWidth().Children(func() {
						for qi := range q.questions {
							item := q.questions[qi]
							ui.Column(c).Gap(theme.Space2).Children(func() {
								head := item.Header
								if head == "" {
									head = "问题 " + itoaQ(qi+1)
								}
								ui.Text(c, head).FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).
									TextColor(ch.pal.AccentInk)
								ui.Text(c, item.Question).FontSize(theme.FontBody).TextColor(ch.pal.Text).Wrap()
								for _, opt := range item.Options {
									ch.questionOption(c, qi, opt, item.MultiSelect)
								}
								if item.MultiSelect {
									ui.Text(c, "可多选").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
								}
							})
						}
					})
				})
			},
			Sound: ch.Sound,
			OnReject: func() {
				ch.stop()
				ch.cancelQuestion()
			},
			OnConfirm: func() {
				if answers := ch.qsel.BuildAnswers(q.questions); answers != nil {
					ch.resolveQuestion(answers)
				}
			},
		})
	})
	if !open {
		// Escape/点击遮罩不能把挂起请求留成无法访问的阻塞层；按停止语义
		// 取消本轮提问，并由 session-end 做最终收尾（重复安全）。
		ch.stop()
		ch.cancelQuestion()
	}
}

// questionOption 渲染一个选项行。
func (ch *Chat) questionOption(c *ui.Context, qi int, opt protocol.QuestionOption, multi bool) {
	selected := ch.qsel.Selected(qi, opt.Label)
	row := ui.ButtonBase(c.Key("question-opt-"+itoaQ(qi+1)+"-"+opt.Label)).FillWidth().
		Padding(theme.Space2, theme.Space3).Radius(theme.RadiusInput).
		AlignItems(ui.Center).Label("question-opt-" + itoaQ(qi+1) + "-" + opt.Label).Checked(selected)
	bg := ch.pal.Card
	border := ch.pal.Hairline
	if selected {
		bg = ch.pal.AccentTint.Over(ch.pal.Card)
		border = ch.pal.Accent
	} else if row.Hovered() {
		bg = ch.pal.Hover.Over(ch.pal.Card)
	}
	if selected {
		row.Background(bg).Shadow(0, 1, 2, 0, ch.pal.ShadowFar)
	} else {
		if row.Pressed() {
			bg = ch.pal.Press.Over(ch.pal.Card)
		}
		row.Background(components.ColorFade(c, row, "bg", bg))
	}
	row.Border(theme.BorderHairline, border)
	title := ch.pal.Text
	if selected {
		title = ch.pal.AccentInk
	}
	row.Children(func() {
		// 选择指示：单选圆点 / 多选方块语义用形状与内部图标双重区分（对齐 Beautiful UI Module 548）。
		shape := theme.RadiusPill
		if multi {
			shape = theme.RadiusSmall
		}
		ind := ui.Box(c).Size(theme.IconBody, theme.IconBody).Shrink(0).Center().Radius(shape).
			Border(1.5, ch.pal.LineStrong).Background(ch.pal.Card)
		if selected {
			ind.BorderColor(ch.pal.Accent).Background(ch.pal.Accent).Children(func() {
				if multi {
					ui.Icon(c, icons.Check).Size(theme.IconXS, theme.IconXS).TextColor(ch.pal.OnAccent)
				} else {
					ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Background(ch.pal.OnAccent)
				}
			})
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
			ui.Text(c, opt.Label).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
				TextColor(title).Wrap()
			if opt.Description != "" {
				ui.Text(c, opt.Description).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
			}
		})
	})
	if row.Clicked() {
		components.EmitAudio(ch.Sound, components.EventTick)
		ch.toggleOption(qi, opt.Label, multi)
	}
}

// itoaQ 极小整数格式化（题号）。
func itoaQ(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}
