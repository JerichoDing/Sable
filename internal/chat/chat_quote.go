package chat

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/icons"
	"sable/internal/theme"
)

func (ch *Chat) composerQuote(c *ui.Context) {
	if ch.composer.quote == "" {
		return
	}
	ui.Row(c.Key("composer-quote")).FillWidth().MinWidth(0).Padding(theme.Space2).Gap(theme.Space2).
		Radius(theme.RadiusInput).Background(ch.pal.Field).AlignItems(ui.Center).Label("待发送引用").Children(func() {
		ui.Icon(c, icons.Quote).Size(theme.IconBody, theme.IconBody).TextColor(ch.pal.Muted).Shrink(0)
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
			ui.Text(c, "引用消息").FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text)
			ui.Text(c, business.TruncateChatText(strings.Join(strings.Fields(ch.composer.quote), " "), 200)).
				FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…").Tooltip(ch.composer.quote)
		})
		if ch.messageAction(c, "移除引用消息", "移除引用消息", icons.Close, false, false).Clicked() {
			ch.composer.quote = ""
			ch.composerRefocus = true
		}
	})
}
