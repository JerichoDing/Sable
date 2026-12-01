package app

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/icons"
	"sable/internal/theme"
)

// Action errors are independent of the sidecar connection and remain visible
// when a sidebar operation finishes on a different page.
func (a *App) showActionError(err error) {
	if err == nil {
		return
	}
	a.actionError = err.Error()
	a.invalidate()
}

func (a *App) actionErrorNotice(c *ui.Context) {
	if a.actionError == "" {
		return
	}
	width, _ := c.Size()
	ui.Column(c.Key("action-error-notice")).Absolute().Right(theme.Space4).Bottom(theme.Space4).
		Width(min(theme.ComposerMenuWidth, max(0, width-2*theme.Space4))).Padding(theme.Space3).
		Gap(theme.Space2).Radius(theme.RadiusCard).Background(a.pal.Card).
		Border(theme.BorderHairline, a.pal.Hairline).Role(ui.RoleAlert).Label("操作失败提示").Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
			ui.Icon(c, icons.AlertCircle).Size(theme.IconBody, theme.IconBody).TextColor(a.pal.Danger).Shrink(0)
			ui.Text(c, "操作未完成").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Grow(1).MinWidth(0)
			if a.iconButton(c.Key("dismiss-action-error"), icons.Close, theme.IconSmall, a.pal.Muted, "关闭操作提示").Clicked() {
				a.actionError = ""
			}
		})
		a.settingsError(c, "操作失败详情", a.actionError)
	})
}
