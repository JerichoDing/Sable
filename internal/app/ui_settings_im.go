package app

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/theme"
)

// The installed CLI is a workspace tool, not an inbound Bot channel. Keep
// the two states distinct so enabling it cannot imply messages are connected.
func (a *App) imSettingsContent(c *ui.Context) {
	a.settingsSection(c, "消息渠道", func() {
		ui.Row(c).FillWidth().Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(theme.ConnectorMarkSize, theme.ConnectorMarkSize).Radius(theme.RadiusCard).
				Background(a.pal.Field).Center().Children(func() {
				ui.Icon(c, iconChat).Size(theme.IconBody, theme.IconBody).TextColor(a.pal.Muted)
			})
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.Space1).Children(func() {
				ui.Text(c, "飞书").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
				a.settingsNote(c, "IM 渠道尚未接入，当前不能接收飞书消息或绑定 Bot。", a.pal.Muted)
			})
		})
	})
	a.settingsSectionWithAction(c.Key("feishu-cli-section"), "工作区工具", func() {
		if a.settingsAction(c, "刷新飞书工具", "刷新", settingsQuiet, a.cliBusy || a.piClient() == nil).Clicked() {
			a.loadCLIIntegrations()
		}
	}, func() {
		a.settingsNote(c, "飞书 CLI 可供 Agent 在当前工作区使用；它不会连接消息渠道。", a.pal.Muted)
		if !a.cliLoaded && !a.cliBusy && a.piClient() != nil {
			a.loadCLIIntegrations()
		}
		if a.cliErr != "" {
			a.settingsError(c, "飞书工具读取错误", a.cliErr)
			return
		}
		if a.cliBusy && !a.cliLoaded {
			a.settingsNote(c, "正在检测飞书 CLI…", a.pal.Muted)
			return
		}
		if a.piClient() == nil {
			a.settingsNote(c, "sidecar 未连接，无法检测飞书 CLI。", a.pal.Muted)
			return
		}
		for _, item := range a.cliIntegrations {
			if item.ID == "lark-cli" {
				a.cliIntegrationCard(c, item)
				return
			}
		}
		a.settingsNote(c, "当前未检测到飞书 CLI 集成。", a.pal.Muted)
	})
}
