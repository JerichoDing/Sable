package chat

import (
	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

// Subpages retain their owner and use one fixed Back row, native focus and
// independent content scrolling. Inner confirmations consume Escape first.
func (ch *Chat) detailSubpage(c *ui.Context, key, backLabel string, body func(), back func()) {
	root := ui.Column(c.Key(key)).Fill().MinHeight(0).Gap(theme.Space2)
	root.Children(func() {
		ui.Row(c).FillWidth().Shrink(0).PaddingX(theme.Space3).Children(func() {
			if textAction(c.Key("back"), ch.pal, backLabel, backLabel, false, false, false, false).Clicked() {
				back()
			}
		})
		ui.Box(c.Key("content")).FillWidth().Grow(1).MinHeight(0).Children(body)
	})
	if root.OverlayShortcut(0, ui.KeyEscape) {
		back()
	}
}

func (ch *Chat) openDetailUsage() {
	if !ch.CanUsage() {
		return
	}
	ch.SetDetailContent(func(c *ui.Context) {
		page := ch.detailUsage
		if page == nil || page.actor != ch.team.actor || page.binding.ID != ch.team.binding.ID || page.binding.Team != ch.team.binding.Team {
			if page != nil {
				page.Close()
			}
			page = ch.NewUsagePanel()
			ch.detailUsage = page
		}
		ch.detailSubpage(c, "detail-usage-page", "返回 Bot 详情", func() { page.View(c) }, func() {
			ch.ClearDetailContent()
			ch.RefocusDetailEntry("detail-usage")
		})
	}, nil)
}
