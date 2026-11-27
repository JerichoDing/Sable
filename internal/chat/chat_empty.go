package chat

import (
	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
	"sable/internal/whale"
)

// An empty replay is not a new session; a queued Bot has no editable
// composer. Neither should invite the user to submit an ordinary prompt.
func (ch *Chat) scopedWelcome(c *ui.Context) {
	ui.Box(c.Key("scoped-welcome")).Grow(1).MinHeight(0).FillWidth().Center().Padding(theme.Space4).Children(func() {
		ui.Column(c).MaxWidthPercent(100).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			if ch.history.only {
				ui.Icon(c, icons.Archive).Size(theme.BotAvatarSize, theme.BotAvatarSize).TextColor(ch.pal.Muted)
				label := "此记录没有消息"
				switch {
				case ch.history.loading:
					label = "正在读取历史记录…"
				case ch.history.err != "":
					label = "历史记录未能载入"
				}
				ui.Text(c, label).FontSize(theme.FontBody).TextColor(ch.pal.Muted)
				return
			}
			b := ch.team.binding
			ch.avatarView(c, whale.Options{Size: theme.DetailAvatarSize, State: ch.whaleState(), Live: true, Pet: true, Label: "Bot 头像"})
			ui.Text(c, b.Name).FontSize(theme.FontTitle).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text).MaxWidthPercent(100).SingleLine().Ellipsis("…").Tooltip(b.Name)
			if b.RoleTitle != "" {
				ui.Text(c, b.RoleTitle).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).MaxWidthPercent(100).SingleLine().Ellipsis("…").Tooltip(b.RoleTitle)
			}
			hint := "在下方输入想交给这个 Bot 的任务。"
			switch {
			case ch.isGroupConversation():
				hint = "群聊投递的执行记录将显示在这里。"
			case b.AutomationTask != "":
				hint = "定时任务的执行记录将显示在这里。"
			case ch.preparing:
				hint = "正在载入 Bot 对话…"
			case ch.teamBlocked():
				hint = "请在下方查看当前运行状态。"
			}
			ui.Text(c, hint).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).Wrap()
			components.Button(c, components.ButtonOptions{Key: "bot-welcome-details", Label: "查看 Bot 资料", Variant: components.VariantNeutral, Size: components.SizeCompact, Sound: ch.Sound, OnClick: ch.RestoreDetails})
		})
	})
}
