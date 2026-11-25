package chat

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

func (ch *Chat) resolveTeamUnknown() {
	t := ch.team
	if t.busy || t.mainActor == "" || t.run.ID != t.resolutionRun || strings.TrimSpace(t.reason) == "" {
		return
	}
	target, client := *t, ch.manager.Client()
	t.busy, t.err = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		_, h, err := ch.manager.teamConnection(client)
		var r team.Run
		if err == nil {
			r, err = h.ResolveUnknown(ctx, target.binding.Team, target.mainActor, target.resolutionRun, target.resolutionID, target.reason)
		}
		ch.manager.dispatch(func() {
			t.busy = false
			if ch.manager.Client() != client {
				t.err = "连接已变化，处理理由已保留。请重新核对结果。"
				ch.manager.changed()
				return
			}
			if r.ID != "" && t.run.ID == target.resolutionRun {
				ch.applyTeamRun(r)
			}
			if err != nil {
				t.err = "处理未完成：" + err.Error()
			} else {
				t.resolutionOpen = false
				t.err = ""
				t.reason = ""
			}
			ch.manager.teamChanged()
			ch.manager.changed()
		})
	}()
}

// Native default/hover/press/focus; busy disables submission; missing Main or
// reason disables mutation. Errors retain the reason; Escape never submits.
func (ch *Chat) teamResolutionDialog(c *ui.Context) {
	if ch.team == nil || !ch.team.resolutionOpen {
		return
	}
	t := ch.team
	ch.dialog(c, "bot-resolution-dialog", &t.resolutionOpen, theme.ProviderConfirmWidth, func() {
		ui.Text(c, "处理未知运行 · "+t.binding.Name).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text)
		ui.Text(c, "以团队 Main 身份关闭此 Bot 的旧执行并核对结果。若结果仍未知，将记录人工结束及处理理由；这不表示之前的外部操作已撤销。其他 Bot 保持运行。").FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).Wrap()
		ui.Text(c, "处理后不会自动重发任务。需要继续时，请使用“恢复任务”并填写新的指令。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
		ui.TextArea(c, &t.reason).Label("Bot 人工处置理由").Placeholder("说明已核对的情况与结束理由").FillWidth().Lines(3, 5).Disabled(t.busy)
		if t.err != "" {
			ui.Text(c, t.err).Label("Bot 人工处置错误").FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Wrap()
		}
		if t.busy {
			ui.Text(c, "正在关闭旧执行并核对持久结果…").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
		}
		ui.Row(c).Gap(theme.Space2).Children(func() {
			if textAction(c.Key("resolution-cancel"), ch.pal, "取消 Bot 人工处置", "返回", false, false, false, false).Clicked() {
				t.resolutionOpen = false
			}
			invalid := strings.TrimSpace(t.reason) == "" || utf8.RuneCountInString(strings.TrimSpace(t.reason)) > 2048 || t.mainActor == "" || t.run.ID != t.resolutionRun
			if textAction(c.Key("resolution-confirm"), ch.pal, "确认 Bot 人工处置", "核对并处理", false, t.busy || invalid, true, false).Clicked() {
				ch.resolveTeamUnknown()
			}
		})
	})
}
