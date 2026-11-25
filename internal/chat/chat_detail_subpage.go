package chat

import (
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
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
	if ch.detailUsage == nil {
		ch.detailUsage = ch.NewUsagePanel()
	}
	if ch.detailUsage == nil {
		return
	}
	ch.SetDetailContent(func(c *ui.Context) {
		ch.detailSubpage(c, "detail-usage-page", "返回 Bot 详情", func() { ch.detailUsage.View(c) }, func() {
			ch.ClearDetailContent()
			ch.RefocusDetailEntry("detail-usage")
		})
	}, nil)
}
